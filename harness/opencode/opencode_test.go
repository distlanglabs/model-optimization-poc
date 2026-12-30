package opencode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVisibleProgress(t *testing.T) {
	p := progress{start: time.Now().Add(-time.Second)}
	p.Write([]byte("\x1b[0m\n> build · model\n"))
	if p.timing.FirstAction != nil {
		t.Fatal("banner counted as progress")
	}
	p.Write([]byte("→ Read cache.go"))
	first := *p.timing.FirstAction
	p.gap(first + 3*time.Second)
	p.gap(first + 4*time.Second)
	if first < time.Second || *p.timing.LongestGap != 3*time.Second {
		t.Fatal("unexpected CLI timings")
	}
}

func TestAllowlist(t *testing.T) {
	dir := t.TempDir()
	if err := configure(dir, Access{Files: []string{"cache.go", "cache_test.go"}, Check: true}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "opencode", "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"resource":"sh check"`) || strings.Count(string(b), `"effect":"allow"`) != 5 {
		t.Fatal("unexpected permissions")
	}
	if configure(t.TempDir(), Access{Files: []string{"*"}}) == nil {
		t.Fatal("wildcard accepted")
	}
}
