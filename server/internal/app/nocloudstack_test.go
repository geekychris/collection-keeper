package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The app names no site: checklist S4 of docs/APP_SIGN_IN.md.
func TestNoSiteNamesInApp(t *testing.T) {
	re := regexp.MustCompile(`(?i)cloud-?stack|hitorro\.com`)
	_ = filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, "_test.go") || strings.HasSuffix(p, ".md") || strings.HasSuffix(p, "go.sum") || strings.HasSuffix(p, "go.mod") {
			return nil
		}
		b, _ := os.ReadFile(p)
		if m := re.Find(b); m != nil {
			t.Errorf("%s names the site: %q", p, m)
		}
		return nil
	})
}
