package cache

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
)

var stages = []struct{ ID, Text string }{
	{"Basic", "Implement a generic Go cache in package cache. New[K comparable,V any](capacity int) *Cache[K,V], methods Set(k K,v V), Get(k K)(V,bool), Delete(k K). Miss returns zero,false. Nonpositive capacity stores nothing. Positive capacity will be enforced in the next step."},
	{"LRU", "Enforce capacity via O(1) least-recently-used eviction. Get hits and Set (including replacement) promote to most recently used. Preserve prior API and behavior."},
	{"Expiry", "Add NewWithClock[K comparable,V any](capacity int, now func() time.Time) *Cache[K,V] and SetWithTTL(k K,v V,ttl time.Duration). New uses real time. Expire at or after deadline, nonpositive TTL never expires. Set clears TTL. Remove expired entries before evicting live ones; preserve LRU among live entries. O(1) LRU operations; expiration cleanup may cost extra."},
	{"Concurrent", "Make all cache operations safe for concurrent use, preserving previous behavior. Avoid races and deadlocks."},
	{"Loading", "Add GetOrLoad(ctx context.Context,k K,load func()(V,error))(V,error). On hit skip load. On miss coalesce overlapping calls per key, share value/error, cache successes only. Different keys must progress independently; never hold cache lock during load. Already canceled callers return ctx.Err() without loading. Any caller including the initiator can cancel promptly without canceling shared work. Preserve all prior behavior."},
}

const rules = " Only read/edit cache.go and optional cache_test.go. Go 1.21, standard library only. You may write your own tests and run them with exactly `sh check` (sandboxed). No other commands. Keep changes focused. Reply briefly."

//go:embed testdata/*.go
var tests embed.FS

const module = "module cache\n\ngo 1.21\n"

func Project() bench.Project {
	// The check script is outside the agent's edit allowlist.
	script := `exec /usr/bin/bwrap --unshare-all --die-with-parent --new-session --clearenv --ro-bind "` + runtime.GOROOT() + `" /go --ro-bind . /src --chdir /src --tmpfs /tmp --dev /dev --proc /proc --setenv PATH /go/bin --setenv HOME /tmp --setenv GOROOT /go --setenv GOPROXY off --setenv CGO_ENABLED 0 /go/bin/go test -timeout=5s .`
	return bench.Project{Revision: "cache-v1", Files: map[string]string{"cache.go": "package cache\n", "go.mod": module, "check": script}}
}

func Tasks(buildCache string) []bench.Task {
	var tasks []bench.Task
	for i, p := range stages {
		tasks = append(tasks, bench.Task{Prompt: bench.Prompt{ID: p.ID, Text: p.Text + rules}, Evaluator: check{i, buildCache}})
	}
	return tasks
}

type check struct {
	index      int
	buildCache string
}

func sandbox(ctx context.Context, dir, cache string, args ...string) *exec.Cmd {
	flags := []string{"--unshare-all", "--die-with-parent", "--new-session", "--ro-bind", dir, "/src", "--chdir", "/src", "--tmpfs", "/tmp", "--dev", "/dev", "--proc", "/proc", "--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64"}
	if cache != "" {
		flags = append(flags, "--ro-bind", runtime.GOROOT(), "/go", "--bind", cache, "/build", "--bind", filepath.Join(dir, "bin"), "/out")
	}
	cmd := exec.CommandContext(ctx, "bwrap", append(flags, args...)...)
	cmd.Env = []string{"PATH=/go/bin:/usr/bin", "GOROOT=/go", "HOME=/tmp", "GOCACHE=/build", "GOPROXY=off", "CGO_ENABLED=1", "GOENV=off", "GORACE=atexit_sleep_ms=0"}
	return cmd
}

func (c check) Evaluate(ctx context.Context, w *bench.Workspace, _ bench.RunRecord) (bench.Evaluation, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	e := bench.Evaluation{Name: stages[c.index].ID, Checks: map[string]bool{}}
	dir, err := os.MkdirTemp("", "hidden-")
	if err != nil {
		return e, err
	}
	defer os.RemoveAll(dir)
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
		return e, err
	}
	src, err := os.ReadFile(filepath.Join(w.Directory, "cache.go"))
	if err != nil {
		return e, err
	}
	files := map[string][]byte{"cache.go": src, "go.mod": []byte(module)}
	for _, p := range stages[:c.index+1] {
		name := p.ID + "_test.go"
		files[name], err = tests.ReadFile("testdata/" + name)
		if err != nil {
			return e, err
		}
		e.Checks[p.ID] = false
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			return e, err
		}
	}
	// Compile separately so the candidate never receives writable build cache access.
	build := sandbox(ctx, dir, c.buildCache, "/go/bin/go", "test", "-race", "-c", "-o", "/out/test", ".")
	if output, err := build.CombinedOutput(); err != nil {
		if strings.Contains(string(output), "cache.go:") || strings.Contains(string(output), "_test.go:") {
			return e, nil
		}
		return e, fmt.Errorf("sandbox compilation failed: %w", err)
	}
	e.Passed = true
	for _, p := range stages[:c.index+1] {
		cmd := sandbox(ctx, dir, "", "/src/bin/test", "-test.timeout=6s", "-test.run=^Test"+p.ID+"$", "-test.v")
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			return e, ctx.Err()
		}
		if err != nil && !strings.Contains(string(out), "=== RUN") {
			return e, errors.New("sandbox test startup failed")
		}
		e.Checks[p.ID] = err == nil && strings.Contains(string(out), "--- PASS: Test"+p.ID+" ")
		e.Passed = e.Passed && e.Checks[p.ID]
	}
	return e, nil
}
