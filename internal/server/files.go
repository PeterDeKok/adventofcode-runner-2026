package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PeterDeKok/adventofcode-runner-2026/internal/runs"
)

// The files origin serves what runs wrote to AOC_OUT (images, pages,
// data). It is a second loopback listener, never the dashboard's origin:
// a generated page runs scripts, and the dashboard's token can submit
// answers. Every response carries a sandbox CSP (an opaque origin: no
// cookies, no storage, no access to the dashboard), with sources limited
// to the run's own folder and no network beyond it. Paths start with a
// random 128-bit token only the authenticated dashboard learns (no referrer
// carries it on): that is what keeps other sites from embedding the files,
// which matters because a generated script can hold data derived from your
// input. (Cross-Origin-Resource-Policy cannot do it: browsers do not treat
// two loopback ports as one site, so same-site would block the dashboard.)

type filesOrigin struct {
	token string
	port  int
}

// StartFiles listens for the files origin on a loopback port.
func (s *Server) StartFiles(ctx context.Context) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	var b [16]byte
	rand.Read(b[:])
	s.files = &filesOrigin{token: hex.EncodeToString(b[:]), port: ln.Addr().(*net.TCPAddr).Port}
	hs := &http.Server{Handler: s.filesHandler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	go hs.Serve(ln)
	return nil
}

// filesBase is the files origin's base URL for a dashboard reached at host
// (the same host name, so both are one site), "" without one.
func (s *Server) filesBase(dashboardHost string) string {
	if s.files == nil {
		return ""
	}
	h, _, err := net.SplitHostPort(dashboardHost)
	if err != nil || !loopbackName(h) {
		h = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s/%s/", net.JoinHostPort(h, strconv.Itoa(s.files.port)), s.files.token)
}

func loopbackName(h string) bool {
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (s *Server) filesHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fo := s.files
		h, port, err := net.SplitHostPort(r.Host)
		if err != nil || !loopbackName(strings.Trim(h, "[]")) || port != strconv.Itoa(fo.port) {
			http.Error(w, "wrong host", http.StatusForbidden) // DNS rebinding
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		}
		// /<token>/<year>/<day>/<run id>/<file path>
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 5)
		if len(parts) < 5 || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(fo.token)) != 1 {
			http.NotFound(w, r)
			return
		}
		year, err1 := strconv.Atoi(parts[1])
		day, err2 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || s.App.Calendar.Check(year, day) != nil {
			http.NotFound(w, r)
			return
		}
		dir, ok := s.runFilesDir(year, day, parts[3])
		name := path.Clean(parts[4])
		if !ok || !filepath.IsLocal(name) {
			http.NotFound(w, r)
			return
		}
		root, err := os.OpenRoot(dir) // no way out of the folder, links included
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		st, err := root.Lstat(filepath.FromSlash(name))
		if err != nil || !st.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		f, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		folder := fmt.Sprintf("http://%s/%s/", r.Host, strings.Join(parts[:4], "/"))
		hd := w.Header()
		hd.Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; "+
			"script-src 'unsafe-inline' "+folder+"; style-src 'unsafe-inline' "+folder+"; img-src data: blob: "+folder+"; "+
			"media-src data: blob: "+folder+"; font-src data: "+folder+"; connect-src "+folder+"; form-action 'none'; base-uri 'none'")
		hd.Set("Cross-Origin-Resource-Policy", "cross-origin") // the dashboard is another origin; the token guards the path
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Cache-Control", "no-store")
		ct := mime.TypeByExtension(path.Ext(name))
		switch strings.ToLower(path.Ext(name)) {
		case ".jsonl", ".ndjson", ".csv", ".tsv", ".log", ".txt", ".md":
			ct = "text/plain; charset=utf-8"
		}
		if ct == "" {
			ct = "application/octet-stream"
		}
		hd.Set("Content-Type", ct)
		http.ServeContent(w, r, "", st.ModTime(), f)
	})
}

// runFilesDir is the AOC_OUT folder of one of the day's runs (by an id
// from the runs log, never a path from the request).
func (s *Server) runFilesDir(year, day int, id string) (string, bool) {
	recs, _, err := s.App.Runs.Read(year, day)
	if err != nil {
		return "", false
	}
	for _, rec := range recs {
		if rec.ID == id && rec.Files > 0 {
			return runs.FilesDir(s.App.Runs.Root, year, day, rec.ID), true
		}
	}
	return "", false
}

type fileEntry struct {
	Name string `json:"name"` // slash-separated, within the run's folder
	Size int64  `json:"size"`
}

// handleRunFiles lists a run's AOC_OUT files, with the base URL to load
// them from (the files origin) and their folder on disk (copy path).
func (s *Server) handleRunFiles(w http.ResponseWriter, r *http.Request) {
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err != nil || s.App.Calendar.Check(year, day) != nil {
		apiError(w, http.StatusBadRequest, errors.New("bad day"))
		return
	}
	id := r.PathValue("id")
	dir, ok := s.runFilesDir(year, day, id)
	if !ok {
		apiError(w, http.StatusNotFound, errors.New("no files for that run"))
		return
	}
	var list []fileEntry
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			rel, _ := filepath.Rel(dir, p)
			list = append(list, fileEntry{Name: filepath.ToSlash(rel), Size: info.Size()})
		}
		return nil
	})
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	if list == nil {
		list = []fileEntry{}
	}
	base := s.filesBase(r.Host)
	if base != "" {
		base += fmt.Sprintf("%d/%d/%s/", year, day, id)
	}
	// host_go: whether the pprof / trace web UI buttons can work (toolui.go).
	writeJSON(w, map[string]any{"base": base, "dir": dir, "files": list, "host_go": s.tools.hasGo() == nil})
}

// maxDataFile: lib/draw keeps a frames file under its 32 MiB budget
// (thinning), plus the end line Close writes. The draw tab's DRAW_MAX
// (web/src/viz.ts) is the same.
const maxDataFile = 33 << 20

// handleRunFile returns one of a run's AOC_OUT files as text, for the
// dashboard to draw data from (points, frames). Text only, at most
// maxDataFile; pages and images load from the files origin instead.
func (s *Server) handleRunFile(w http.ResponseWriter, r *http.Request) {
	year := s.year(r)
	day, err := strconv.Atoi(r.PathValue("day"))
	if err != nil || s.App.Calendar.Check(year, day) != nil {
		apiError(w, http.StatusBadRequest, errors.New("bad day"))
		return
	}
	dir, ok := s.runFilesDir(year, day, r.PathValue("id"))
	name := path.Clean(r.URL.Query().Get("name"))
	if !ok || !filepath.IsLocal(name) {
		apiError(w, http.StatusNotFound, errors.New("no such file"))
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		apiError(w, http.StatusNotFound, errors.New("no such file"))
		return
	}
	defer root.Close()
	st, err := root.Lstat(filepath.FromSlash(name))
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxDataFile {
		apiError(w, http.StatusNotFound, errors.New("no such file (or over 33 MiB)"))
		return
	}
	b, err := root.ReadFile(filepath.FromSlash(name))
	if err != nil {
		apiError(w, http.StatusNotFound, errors.New("no such file"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}
