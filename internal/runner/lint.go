package runner

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LintRepo looks for puzzle data committed to a solution repo: tracked files
// whose content equals any locally stored input or sample, files named like
// inputs, and saved puzzle pages. It only warns; the caller decides.
func LintRepo(repoDir, dataDir string) []string {
	known := knownInputs(filepath.Join(dataDir, "inputs"))
	out, err := exec.Command("git", "-C", repoDir, "ls-files", "-z").Output()
	if err != nil {
		return nil // not a git repo: nothing is committed
	}
	var warnings []string
	for _, f := range bytes.Split(out, []byte{0}) {
		name := string(f)
		if name == "" {
			continue
		}
		p := filepath.Join(repoDir, name)
		st, err := os.Lstat(p)
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
			continue // an empty file (e.g. a test fixture) holds no puzzle data
		}
		base := strings.ToLower(filepath.Base(name))
		if base == "input.txt" || strings.HasSuffix(base, ".input") || strings.HasPrefix(base, "input") && strings.HasSuffix(base, ".txt") {
			warnings = append(warnings, name+": looks like a puzzle input; inputs must not be committed")
			continue
		}
		if st.Size() > 1<<20 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(b)
		if what, ok := known[hex.EncodeToString(sum[:])]; ok {
			warnings = append(warnings, name+": identical to a stored puzzle "+what+"; it must not be committed")
			continue
		}
		if bytes.Contains(b, []byte(`<article class="day-desc">`)) {
			warnings = append(warnings, name+": contains puzzle text; it must not be committed")
		}
	}
	return warnings
}

// knownInputs maps content hashes of stored inputs and samples to their kind.
// The directory name is the hash, so nothing is read but the answers' kind.
func knownInputs(root string) map[string]string {
	known := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || len(d.Name()) != 64 {
			return nil
		}
		kind := "input"
		if f, err := os.Open(filepath.Join(p, "answers.toml")); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if strings.Contains(sc.Text(), `kind = "sample"`) {
					kind = "sample"
				}
			}
			f.Close()
		}
		known[d.Name()] = kind
		return fs.SkipDir
	})
	return known
}
