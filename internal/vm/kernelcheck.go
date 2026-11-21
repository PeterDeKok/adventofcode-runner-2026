package vm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PinnedKernel returns the kernel version and sha256 the kernel Dockerfile
// builds.
func PinnedKernel() (version, sha string, err error) {
	b, err := files.ReadFile("files/kernel/Dockerfile")
	if err != nil {
		return "", "", err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "ARG KVER="); ok {
			version = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(l, "ARG KSHA256="); ok {
			sha = strings.TrimSpace(v)
		}
	}
	if version == "" || sha == "" {
		return "", "", errors.New("kernel Dockerfile lacks KVER or KSHA256")
	}
	return version, sha, nil
}

// LatestLTS asks kernel.org for the newest longterm release and its sha256
// (from the signed sums list). A developer tool for keeping the pin current;
// tests never call it.
func LatestLTS(ctx context.Context) (version, sha string, err error) {
	get := func(url string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		req.Header.Set("User-Agent", "aoc-runner-kernel-check")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	}
	b, err := get("https://www.kernel.org/releases.json")
	if err != nil {
		return "", "", err
	}
	var rel struct {
		Releases []struct {
			Moniker string `json:"moniker"`
			Version string `json:"version"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		return "", "", err
	}
	for _, r := range rel.Releases { // newest branch first
		if r.Moniker == "longterm" {
			version = r.Version
			break
		}
	}
	if version == "" {
		return "", "", errors.New("kernel.org lists no longterm release")
	}
	major, _, _ := strings.Cut(version, ".")
	sums, err := get("https://cdn.kernel.org/pub/linux/kernel/v" + major + ".x/sha256sums.asc")
	if err != nil {
		return "", "", err
	}
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[1] == "linux-"+version+".tar.xz" {
			return version, f[0], nil
		}
	}
	return "", "", fmt.Errorf("no sha256 for linux-%s.tar.xz", version)
}
