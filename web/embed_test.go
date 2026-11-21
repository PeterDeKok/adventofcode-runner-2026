package web

import (
	"io/fs"
	"strings"
	"testing"
)

// A built dashboard must keep the placeholder the server swaps for the
// session token; without a build only the placeholder file exists.
func TestDistKeepsSessionPlaceholder(t *testing.T) {
	b, err := fs.ReadFile(Dist(), "index.html")
	if err != nil {
		t.Skip("dashboard not built (make web)")
	}
	if !strings.Contains(string(b), "<!--AOC_SESSION-->") {
		t.Fatal("index.html lost the <!--AOC_SESSION--> placeholder; the dashboard would have no token")
	}
	if strings.Contains(string(b), "fonts.googleapis") || strings.Contains(string(b), "http://") {
		t.Fatal("dashboard loads something from the network")
	}
}
