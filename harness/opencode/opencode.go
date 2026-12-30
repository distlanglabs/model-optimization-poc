package opencode

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
)

// Access grants only the specified files and optional sandbox test command.
type Access struct {
	Files []string
	Check bool
}

func configure(dir string, access Access) error {
	if err := os.Mkdir(filepath.Join(dir, "opencode"), 0700); err != nil {
		return err
	}
	rules := []map[string]string{{"action": "*", "resource": "*", "effect": "deny"}}
	for _, file := range access.Files {
		if !regexp.MustCompile(`^[a-zA-Z0-9_]+\.go$`).MatchString(file) {
			return errors.New("expected simple Go filename")
		}
		for _, action := range []string{"read", "edit"} {
			rules = append(rules, map[string]string{"action": action, "resource": file, "effect": "allow"})
		}
	}
	if access.Check {
		rules = append(rules, map[string]string{"action": "shell", "resource": "sh check", "effect": "allow"})
	}
	config, err := json.Marshal(map[string]any{"plugins": []string{"@distlang/opencode-plugin@0.4.1"}, "permissions": rules})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode", "opencode.json"), config, 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "state"), []byte(`{"enabled":true}`), 0600)
}

type server struct {
	url string
	env []string
}
type Harness struct {
	model bench.Model
	server
}

func Start(ctx context.Context, base string, access Access) (func(bench.Model) Harness, func(), error) {
	dir, err := os.MkdirTemp("", "bench-config-")
	if err != nil {
		return nil, nil, err
	}
	if err := configure(dir, access); err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	s, stop, err := startServer(ctx, dir, base)
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	return func(m bench.Model) Harness { return Harness{m, s} }, func() { stop(); os.RemoveAll(dir) }, nil
}

// One plugin process must observe all prompts; separate standalone invocations
// replace the previous interaction in the local debugger.
func startServer(ctx context.Context, config, base string) (server, func(), error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return server{}, nil, err
	}
	// OpenCode owns its existing sign-in. Never forward provider keys or global plugin settings.
	env := []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "XDG_CONFIG_HOME=" + config,
		"OPENCODE_SERVER_PASSWORD=" + hex.EncodeToString(key[:]),
		"DISTLANG_OPENCODE_STATE_FILE=" + filepath.Join(config, "state"),
		"DISTLANG_BIN=/usr/bin/false", "DISTLANG_AGENT_DEBUGGER_BASE_URL=" + base}
	cmd := exec.CommandContext(ctx, "opencode", "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir = config
	cmd.Env = env
	out, err := cmd.StdoutPipe()
	if err != nil {
		return server{}, nil, err
	}
	if err := cmd.Start(); err != nil {
		return server{}, nil, err
	}
	stop := func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	reader := bufio.NewReader(out)
	line, _ := reader.ReadString('\n')
	go io.Copy(io.Discard, reader)
	url := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+`).FindString(line)
	if url == "" {
		stop()
		return server{}, nil, errors.New("OpenCode server failed to start")
	}
	return server{url, env}, stop, nil
}

func (o Harness) Execute(ctx context.Context, w *bench.Workspace, p bench.Prompt) (bench.ExecutionResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	id := w.SessionID
	if id == "" {
		var b [13]byte
		if _, err := rand.Read(b[:]); err != nil {
			return bench.ExecutionResult{}, err
		}
		id = "ses_" + hex.EncodeToString(b[:])
	}
	fmt.Fprintln(os.Stderr, o.model, p.ID)
	cmd := exec.CommandContext(ctx, "opencode", "run", "--server", o.url, "--archived", "--model", o.model.String(), "--session", id, p.Text)
	cmd.Dir = w.Directory
	cmd.Env = o.env
	stream := &progress{start: time.Now()}
	cmd.Stdout, cmd.Stderr = stream, stream
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return bench.ExecutionResult{}, ctx.Err()
		}
		return bench.ExecutionResult{}, errors.New("OpenCode execution failed (output suppressed)")
	}
	return bench.ExecutionResult{SessionID: id, Latency: stream.finish()}, nil
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

type progress struct {
	start  time.Time
	last   time.Duration
	timing bench.Latency
}

// Count visible CLI output bursts, excluding the agent/model banner. Discard
// the bytes immediately: tool output and model text are private.
func (s *progress) Write(b []byte) (int, error) {
	now := time.Since(s.start)
	for _, line := range strings.Split(ansi.ReplaceAllString(string(b), ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "> build") {
			continue
		}
		if s.timing.FirstAction == nil {
			s.timing.FirstAction = &now
		}
		s.gap(now)
	}
	return len(b), nil
}
func (s *progress) gap(now time.Duration) {
	gap := now - s.last
	if s.timing.LongestGap == nil || gap > *s.timing.LongestGap {
		s.timing.LongestGap = &gap
	}
	s.last = now
}
func (s *progress) finish() bench.Latency { s.gap(time.Since(s.start)); return s.timing }
