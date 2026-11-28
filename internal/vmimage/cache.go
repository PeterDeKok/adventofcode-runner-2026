package vmimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

// MaxDownload bounds one download (the Go toolchain is about 70 MB).
const MaxDownload = 4 << 30

// Cache keeps verified downloads by their sha256: Dir/sha256/<hex>. A file is
// there only after its content matched its hash (written to a temporary file,
// checked, then renamed into place), so a hit needs no network.
type Cache struct {
	Dir    string
	Client *http.Client // default http.DefaultClient
	Log    io.Writer    // one line per download; nil for none

	registryScheme string // "https"; tests use "http" for a fake registry
}

func (c *Cache) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return http.DefaultClient
}

// Path is where the file with this sha256 is (or would be) kept.
func (c *Cache) Path(sum string) string { return filepath.Join(c.Dir, "sha256", sum) }

// Has reports whether the file with this sha256 is cached.
func (c *Cache) Has(sum string) bool {
	_, err := os.Stat(c.Path(sum))
	return err == nil
}

// Get returns the path of the file with this sha256, downloading it from
// url first unless it is cached.
func (c *Cache) Get(ctx context.Context, url, sum string) (string, error) {
	return c.GetWith(ctx, url, sum, func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	})
}

// GetWith is Get with the request built by newReq (for registry blobs, which
// need a token). label names the download in messages.
func (c *Cache) GetWith(ctx context.Context, label, sum string, newReq func(context.Context) (*http.Request, error)) (string, error) {
	if !hexRE.MatchString(sum) {
		return "", fmt.Errorf("%s: bad sha256 %q", label, sum)
	}
	dst := c.Path(sum)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	req, err := newReq(ctx)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "aoc")
	resp, err := c.client().Do(req)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && resp.Header.Get("WWW-Authenticate") != "" {
		return "", &unauthorized{challenge: resp.Header.Get("WWW-Authenticate")}
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", label, resp.Status)
	}
	if c.Log != nil {
		size := ""
		if resp.ContentLength >= 1e6 {
			size = fmt.Sprintf(" (%.1f MB)", float64(resp.ContentLength)/1e6)
		}
		fmt.Fprintf(c.Log, "downloading %s%s\n", label, size)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, MaxDownload+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("download %s: %w", label, err)
	}
	if n > MaxDownload {
		return "", fmt.Errorf("download %s: larger than %d bytes", label, int64(MaxDownload))
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return "", fmt.Errorf("download %s: sha256 %s, want %s (the pin or the download is wrong; nothing was kept)", label, got, sum)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", err
	}
	return dst, nil
}
