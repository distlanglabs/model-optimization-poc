package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	bench "github.com/distlanglabs/model-optimization-poc"
	"github.com/distlanglabs/model-optimization-poc/benchmarks/calculator"
)

func TestSandbox(t *testing.T) {
	if os.Getenv("TEST_SANDBOX") != "1" {
		t.Skip("set TEST_SANDBOX=1 to check Linux bubblewrap")
	}
	const reference = `package calculator
import "errors"
func Add(a,b int)int{return a+b}
func Subtract(a,b int)int{return a-b}
func Multiply(a,b int)int{return a*b}
func Divide(a,b int)(int,error){
 if b==0{return 0,errors.New("zero")}
 return a/b,nil
}`
	w := &bench.Workspace{Directory: t.TempDir()}
	for _, tc := range []struct {
		source string
		pass   bool
	}{
		{"package calculator\n", false},
		{reference, true},
	} {
		if err := os.WriteFile(filepath.Join(w.Directory, "calculator.go"), []byte(tc.source), 0600); err != nil {
			t.Fatal(err)
		}
		result, err := (calculator.Tests{}).Evaluate(context.Background(), w, bench.RunRecord{})
		if err != nil || result.Passed != tc.pass {
			t.Fatalf("evaluation: %+v, error: %v", result, err)
		}
	}
}
