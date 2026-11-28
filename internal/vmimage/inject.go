package vmimage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// GuestCAFile is where an image keeps the host's CA bundle: the first path
// Go's crypto/x509 and Debian's OpenSSL look at.
const GuestCAFile = "/etc/ssl/certs/ca-certificates.crt"

// mountPoints are directories the agent mounts over (the root filesystem is
// read-only, so they must exist in the image).
var mountPoints = []string{"/proc", "/sys", "/dev", "/tmp", "/run", "/work", "/input", "/cache"}

// Inject adds what aoc puts in every image: the guest agent at /aoc/agent
// (the VM's init), the image environment at /aoc/env.json, the executor name
// at /aoc/executor, the host's CA bundle and the agent's mount points.
// Anything a download put under /aoc was skipped already.
func Inject(t *Tree, agentBin []byte, r Recipe, ca []byte) error {
	if len(agentBin) == 0 {
		return errors.New("no agent binary")
	}
	env, err := json.Marshal(r.Environ())
	if err != nil {
		return err
	}
	if err := t.Mkdir("/aoc", 0o755); err != nil {
		return err
	}
	for _, f := range []struct {
		path string
		perm uint32
		data []byte
	}{
		{"/aoc/agent", 0o755, agentBin},
		{"/aoc/env.json", 0o644, env},
		{"/aoc/executor", 0o644, []byte(r.Name + "\n")},
		{GuestCAFile, 0o644, ca},
	} {
		if err := t.Put(f.path, f.perm, f.data); err != nil {
			return fmt.Errorf("%s: %w", f.path, err)
		}
	}
	for _, d := range mountPoints {
		perm := uint32(0o755)
		if d == "/tmp" {
			perm = 0o1777
		}
		if err := t.Mkdir(d, perm); err != nil {
			return fmt.Errorf("%s: %w", d, err)
		}
	}
	return nil
}

// hostCAFiles are the bundle files Go's crypto/x509 tries on Linux, in its
// order (crypto/x509/root_linux.go).
var hostCAFiles = []string{
	"/etc/ssl/certs/ca-certificates.crt",                // Debian/Ubuntu/Gentoo etc.
	"/etc/pki/tls/certs/ca-bundle.crt",                  // Fedora/RHEL 6
	"/etc/ssl/ca-bundle.pem",                            // OpenSUSE
	"/etc/pki/tls/cacert.pem",                           // OpenELEC
	"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", // CentOS/RHEL 7
	"/etc/ssl/cert.pem",                                 // Alpine Linux
}

// HostCABundle reads the host's CA bundle for an image: $SSL_CERT_FILE if
// set, else the first of the files Go checks on Linux. The base userland has
// none, and the host's also carries proxy and corporate CAs. It is part of
// the image's identity, so a host CA change rebuilds the images.
func HostCABundle() (path string, data []byte, err error) {
	return hostCABundle(os.Getenv("SSL_CERT_FILE"), hostCAFiles)
}

func hostCABundle(env string, files []string) (string, []byte, error) {
	check := func(p string, b []byte) (string, []byte, error) {
		if !bytes.Contains(b, []byte("-----BEGIN CERTIFICATE-----")) {
			return "", nil, fmt.Errorf("CA bundle %s holds no PEM certificates", p)
		}
		return p, b, nil
	}
	if env != "" {
		b, err := os.ReadFile(env)
		if err != nil {
			return "", nil, fmt.Errorf("SSL_CERT_FILE: %w", err)
		}
		return check(env, b)
	}
	for _, p := range files {
		if b, err := os.ReadFile(p); err == nil {
			return check(p, b)
		}
	}
	return "", nil, fmt.Errorf("no CA bundle on this host (looked in %s): set SSL_CERT_FILE to a PEM bundle; VM images need one for HTTPS", strings.Join(files, ", "))
}
