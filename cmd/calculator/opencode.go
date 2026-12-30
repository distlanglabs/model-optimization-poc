package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	bench "github.com/distlanglabs/model-optimization-poc"
)

const settings = `{
 "plugins":["@distlang/opencode-plugin@0.4.1"],
 "permissions":[
  {"action":"*","resource":"*","effect":"deny"},
  {"action":"read","resource":"calculator.go","effect":"allow"},
  {"action":"edit","resource":"calculator.go","effect":"allow"}
 ]
}`

func configure(dir string) error {
	if err := os.Mkdir(filepath.Join(dir, "opencode"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode", "opencode.json"), []byte(settings), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "state"), []byte(`{"enabled":true}`), 0600)
}

type server struct {
	url string
	env []string
}
type openCode struct {
	model bench.Model
	server
}

// One plugin process must observe both prompts; separate standalone invocations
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

func (o openCode) Execute(ctx context.Context, w *bench.Workspace, p bench.Prompt) (bench.ExecutionResult, error) {
	id := w.SessionID
	if id == "" {
		var b [13]byte
		if _, err := rand.Read(b[:]); err != nil {
			return bench.ExecutionResult{}, err
		}
		id = "ses_" + hex.EncodeToString(b[:])
	}
	fmt.Println(o.model, p.ID)
	cmd := exec.CommandContext(ctx, "opencode", "run", "--server", o.url, "--archived", "--model", o.model.String(), "--session", id, p.Text)
	cmd.Dir = w.Directory
	cmd.Env = o.env
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return bench.ExecutionResult{}, ctx.Err()
		}
		return bench.ExecutionResult{}, errors.New("OpenCode execution failed (output suppressed)")
	}
	return bench.ExecutionResult{SessionID: id}, nil
}
