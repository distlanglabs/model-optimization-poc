// Command calculator runs the opt-in two-model smoke test.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
)

var prompts = bench.PromptSeries{
	{ID: "basic", Text: "Edit only calculator.go in package calculator. Implement Add(a, b int) int and Subtract(a, b int) int. Only file read and edit tools are available. Do not run commands or create tests. Reply done."},
	{ID: "extend", Text: "Keep the existing functions. In calculator.go add Multiply(a, b int) int and Divide(a, b int) (int, error) with integer division, a non-nil error on zero divisor and nil error otherwise. Only read and edit calculator.go. No commands or tests. Reply done."},
}

const checks = `package calculator
import "testing"
func TestCalculator(t *testing.T) {
 for _,p:=range [][2]int{{8,3},{-7,2},{0,-4},{7,0}}{
  a,b:=p[0],p[1]
  if Add(a,b)!=a+b || Subtract(a,b)!=a-b || Multiply(a,b)!=a*b {t.Fail()}
  q,err:=Divide(a,b)
  if b==0 {if err==nil{t.Fail()}} else if err!=nil || q!=a/b {t.Fail()}
 }
}`

type goTests struct{}

func (goTests) Evaluate(ctx context.Context, w *bench.Workspace, _ bench.RunRecord) (bench.Evaluation, error) {
	result := bench.Evaluation{Name: "TestCalculator"}
	dir, err := os.MkdirTemp("", "check-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	src, err := os.ReadFile(filepath.Join(w.Directory, "calculator.go"))
	if err != nil {
		return result, err
	}
	for name, body := range map[string]string{"calculator.go": string(src), "calculator_test.go": checks} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			return result, err
		}
	}
	// Expose only the Go distribution and two source files to generated code.
	cmd := exec.CommandContext(ctx, "bwrap", "--unshare-all", "--die-with-parent", "--new-session",
		"--ro-bind", runtime.GOROOT(), "/go", "--ro-bind", dir, "/src", "--chdir", "/src",
		"--tmpfs", "/tmp", "--dev", "/dev", "--proc", "/proc",
		"/go/bin/go", "test", "-timeout=5s", "calculator.go", "calculator_test.go")
	cmd.Env = []string{"PATH=/go/bin", "GOROOT=/go", "HOME=/tmp", "GOCACHE=/tmp/cache", "GOPROXY=off", "CGO_ENABLED=0", "GOENV=off"}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err == nil {
		result.Passed = true
	} else if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || !bytes.Contains(out, []byte("FAIL")) {
		return bench.Evaluation{}, errors.New("sandboxed Go test could not run")
	}
	return result, nil
}

func main() {
	port := flag.Uint("port", 4817, "local debugger port")
	flag.Parse()
	if err := run(*port); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(port uint) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	d := debugger{base: fmt.Sprintf("http://127.0.0.1:%d", port)}
	var health struct{ Service, Mode string }
	if err := d.get(ctx, "/health", &health); err != nil || health.Service != "distlang-agent-debugger" || health.Mode != "local" {
		return errors.New("local debugger unavailable")
	}
	config, err := os.MkdirTemp("", "bench-config-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(config)
	if err := configure(config); err != nil {
		return err
	}
	server, stop, err := startServer(ctx, config, d.base)
	if err != nil {
		return err
	}
	defer stop()
	var e bench.Experiment
	for _, name := range []string{"gpt-6.1-terra", "gpt-6.3-astra"} {
		model := bench.Model{Provider: "openai", Name: name}
		e.Runners = append(e.Runners, bench.Runner{
			ID: name, Model: model, Harness: openCode{model, server}, Debugger: debugger{base: d.base, model: model}, Evaluator: goTests{},
			Project: bench.Project{Revision: "calculator-v1", Files: map[string]string{"calculator.go": "package calculator\n", "go.mod": "module calculator\n\ngo 1.21\n"}}, Prompts: prompts,
		})
	}
	records, err := e.Run(ctx)
	for _, r := range records {
		if r.Evaluation.Name == "" || err != nil && r.ID == records[len(records)-1].ID {
			continue
		}
		m := r.Session.Metrics
		var elapsed time.Duration
		for _, x := range r.Executions {
			elapsed += x.Duration
		}
		version := "unknown"
		if r.Model.Pricing != nil {
			version = r.Model.Pricing.Version
		}
		fmt.Printf("%s pass=%t duration=%s input=%s output=%s cached=%s reasoning=%s tools=%d reportedUSD=%s estimatedUSD=%s pricing=%s verification=%.1f\n",
			r.Model, r.Evaluation.Passed, elapsed.Round(time.Millisecond), value(m.Input), value(m.Output), value(m.Cached), value(m.Reasoning), m.ToolCalls, value(m.ReportedUSD), value(m.EstimatedUSD), version, r.Assessment.Scores["verification"])
	}
	return err
}

func value[T int64 | float64](p *T) string {
	if p == nil {
		return "unknown"
	}
	if amount, ok := any(*p).(float64); ok {
		return fmt.Sprintf("%.10g", amount)
	}
	return fmt.Sprint(*p)
}
