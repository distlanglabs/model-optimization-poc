package cache

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	bench "github.com/distlanglabs/model-optimization-poc"
)

func TestSandbox(t *testing.T) {
	if os.Getenv("TEST_SANDBOX") != "1" {
		t.Skip("set TEST_SANDBOX=1 to check Linux bubblewrap with Go -race")
	}
	w := &bench.Workspace{Directory: t.TempDir()}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(w.Directory, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range Project().Files {
		write(name, body)
	}
	tasks := Tasks(t.TempDir())
	verify := func(index int, want bool) {
		t.Helper()
		e, err := tasks[index].Evaluator.Evaluate(context.Background(), w, bench.RunRecord{})
		if err != nil || e.Passed != want || len(e.Checks) != index+1 {
			t.Fatalf("stage %d: %+v, %v", index, e, err)
		}
	}
	verify(0, false)
	write("cache.go", `package cache
type Cache[K comparable,V any] struct{n int; m map[K]V}
func New[K comparable,V any](n int)*Cache[K,V]{return &Cache[K,V]{n,make(map[K]V)}}
func(c *Cache[K,V])Set(k K,v V){if c.n>0{c.m[k]=v}}
func(c *Cache[K,V])Get(k K)(V,bool){v,ok:=c.m[k];return v,ok}
func(c *Cache[K,V])Delete(k K){delete(c.m,k)}
`)
	write("cache_test.go", `package cache
import "testing"
func TestSelf(t *testing.T){t.Fatal("must be excluded from hidden evaluation")}`)
	cmd := exec.Command("sh", "check")
	cmd.Dir = w.Directory
	if b, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(b), "must be excluded") {
		t.Fatalf("self-test: %s, %v", b, err)
	}
	verify(0, true)
	verify(1, false)
}
