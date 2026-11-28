package vmimage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

// The base userland comes from an OCI registry over HTTPS, with no Docker:
// an anonymous bearer token if the registry asks for one, the pinned image
// index (manifest list), its linux/amd64 manifest, and its layer blobs. Every
// piece is addressed by digest and goes through the download cache, which
// checks it, so one pinned index digest pins every byte, and a rebuild with
// everything cached needs no network.

// Layer is one cached, verified base layer, in apply order.
type Layer struct {
	Path      string // the blob in the cache
	MediaType string
	Gzip      bool
}

const (
	mtOCIIndex     = "application/vnd.oci.image.index.v1+json"
	mtDockerList   = "application/vnd.docker.distribution.manifest.list.v2+json"
	mtOCIManifest  = "application/vnd.oci.image.manifest.v1+json"
	mtDockerManif  = "application/vnd.docker.distribution.manifest.v2+json"
	mtOCILayerGz   = "application/vnd.oci.image.layer.v1.tar+gzip"
	mtOCILayer     = "application/vnd.oci.image.layer.v1.tar"
	mtDockerLayer  = "application/vnd.docker.image.rootfs.diff.tar.gzip"
	acceptManifest = mtOCIIndex + ", " + mtDockerList + ", " + mtOCIManifest + ", " + mtDockerManif
)

type ociDescriptor struct {
	MediaType string       `json:"mediaType"`
	Digest    string       `json:"digest"`
	Size      int64        `json:"size"`
	Platform  *ociPlatform `json:"platform"`
}

type ociPlatform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type ociManifest struct {
	MediaType string          `json:"mediaType"`
	Manifests []ociDescriptor `json:"manifests"` // an index
	Layers    []ociDescriptor `json:"layers"`    // an image manifest
}

// registry talks to one repository of one registry.
type registry struct {
	c      *Cache
	scheme string
	host   string
	repo   string

	mu    sync.Mutex
	token string
}

// BaseLayers fetches an oci download's linux/amd64 layers into the cache.
func (c *Cache) BaseLayers(ctx context.Context, d Download) ([]Layer, error) {
	host, repo, err := d.OCIRef()
	if err != nil {
		return nil, err
	}
	scheme := c.registryScheme
	if scheme == "" {
		scheme = "https"
	}
	r := &registry{c: c, scheme: scheme, host: host, repo: repo}
	m, err := r.manifest(ctx, d.SHA256)
	if err != nil {
		return nil, err
	}
	if len(m.Manifests) > 0 || m.MediaType == mtOCIIndex || m.MediaType == mtDockerList {
		var pick *ociDescriptor
		for i, md := range m.Manifests {
			if md.Platform != nil && md.Platform.OS == "linux" && md.Platform.Architecture == "amd64" {
				pick = &m.Manifests[i]
				break
			}
		}
		if pick == nil {
			return nil, fmt.Errorf("%s: the image index has no linux/amd64 image", d.URL)
		}
		sum, ok := strings.CutPrefix(pick.Digest, "sha256:")
		if !ok {
			return nil, fmt.Errorf("%s: linux/amd64 manifest digest %q is not sha256", d.URL, pick.Digest)
		}
		if m, err = r.manifest(ctx, sum); err != nil {
			return nil, err
		}
		if len(m.Manifests) > 0 {
			return nil, fmt.Errorf("%s: nested image index", d.URL)
		}
	}
	if len(m.Layers) == 0 {
		return nil, fmt.Errorf("%s: image manifest has no layers", d.URL)
	}
	var out []Layer
	for _, l := range m.Layers {
		var gz bool
		switch l.MediaType {
		case mtOCILayerGz, mtDockerLayer:
			gz = true
		case mtOCILayer:
		default:
			return nil, fmt.Errorf("%s: layer %s has media type %q (aoc reads gzip or plain tar layers)", d.URL, l.Digest, l.MediaType)
		}
		sum, ok := strings.CutPrefix(l.Digest, "sha256:")
		if !ok {
			return nil, fmt.Errorf("%s: layer digest %q is not sha256", d.URL, l.Digest)
		}
		p, err := r.blob(ctx, "blobs", sum, "")
		if err != nil {
			return nil, err
		}
		out = append(out, Layer{Path: p, MediaType: l.MediaType, Gzip: gz})
	}
	return out, nil
}

func (r *registry) manifest(ctx context.Context, sum string) (ociManifest, error) {
	var m ociManifest
	p, err := r.blob(ctx, "manifests", sum, acceptManifest)
	if err != nil {
		return m, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("manifest sha256:%s: %w", sum, err)
	}
	return m, nil
}

// blob fetches /v2/REPO/{manifests,blobs}/sha256:SUM through the cache.
func (r *registry) blob(ctx context.Context, kind, sum, accept string) (string, error) {
	u := fmt.Sprintf("%s://%s/v2/%s/%s/sha256:%s", r.scheme, r.host, r.repo, kind, sum)
	label := fmt.Sprintf("%s/%s@sha256:%.12s (%s)", r.host, r.repo, sum, strings.TrimSuffix(kind, "s"))
	if r.c.Has(sum) {
		return r.c.Path(sum), nil
	}
	newReq := func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		r.mu.Lock()
		if r.token != "" {
			req.Header.Set("Authorization", "Bearer "+r.token)
		}
		r.mu.Unlock()
		return req, nil
	}
	p, err := r.c.GetWith(ctx, label, sum, newReq)
	var ue *unauthorized
	if errors.As(err, &ue) {
		if terr := r.login(ctx, ue.challenge); terr != nil {
			return "", fmt.Errorf("%s: %w", label, terr)
		}
		p, err = r.c.GetWith(ctx, label, sum, newReq)
		if errors.As(err, &ue) {
			return "", fmt.Errorf("%s: refused after login: %w", label, err)
		}
	}
	return p, err
}

// unauthorized is a 401 with the registry's WWW-Authenticate challenge.
type unauthorized struct{ challenge string }

func (u *unauthorized) Error() string { return "401 Unauthorized" }

// login gets an anonymous pull token from the challenge's realm.
func (r *registry) login(ctx context.Context, challenge string) error {
	scheme, params, ok := strings.Cut(challenge, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return fmt.Errorf("registry wants %q authentication (aoc pulls anonymously with a bearer token)", challenge)
	}
	p := parseChallenge(params)
	realm, err := url.Parse(p["realm"])
	if err != nil || realm.Host == "" || (realm.Scheme != "https" && realm.Scheme != r.scheme) {
		return fmt.Errorf("registry token realm %q: want https", p["realm"])
	}
	q := realm.Query()
	if s := p["service"]; s != "" {
		q.Set("service", s)
	}
	q.Set("scope", "repository:"+r.repo+":pull")
	realm.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "aoc")
	resp, err := r.c.client().Do(req)
	if err != nil {
		return fmt.Errorf("registry token: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("registry token: %s", resp.Status)
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&t); err != nil {
		return fmt.Errorf("registry token: %w", err)
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if t.Token == "" {
		return errors.New("registry token: empty")
	}
	r.mu.Lock()
	r.token = t.Token
	r.mu.Unlock()
	return nil
}

// parseChallenge reads key="value" pairs, separated by commas.
func parseChallenge(s string) map[string]string {
	out := map[string]string{}
	for s = strings.TrimSpace(s); s != ""; {
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		k = strings.ToLower(strings.TrimSpace(k))
		var v string
		if strings.HasPrefix(rest, `"`) {
			end := strings.Index(rest[1:], `"`)
			if end < 0 {
				break
			}
			v, rest = rest[1:1+end], rest[2+end:]
		} else {
			v, rest, _ = strings.Cut(rest, ",")
			rest = "," + rest
		}
		out[k] = v
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ","))
	}
	return out
}
