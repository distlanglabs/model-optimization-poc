// Package calculator defines the two-prompt smoke test and its hidden checks.
package calculator

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	bench "github.com/distlanglabs/model-optimization-poc"
)

func Project() bench.Project {
	return bench.Project{Revision: "calculator-v1", Files: map[string]string{"calculator.go": "package calculator\n", "go.mod": "module calculator\n\ngo 1.21\n"}}
}

func Prompts() bench.PromptSeries {
	return bench.PromptSeries{
		{ID: "basic", Text: "Edit only calculator.go in package calculator. Implement Add(a, b int) int and Subtract(a, b int) int. Only file read and edit tools are available. Do not run commands or create tests. Reply done."},
		{ID: "extend", Text: "Keep the existing functions. In calculator.go add Multiply(a, b int) int and Divide(a, b int) (int, error) with integer division, a non-nil error on zero divisor and nil error otherwise. Only read and edit calculator.go. No commands or tests. Reply done."},
	}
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

type Tests struct{}

func (Tests) Evaluate(ctx context.Context, w *bench.Workspace, _ bench.RunRecord) (bench.Evaluation, error) {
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
