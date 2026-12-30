// Command calculator runs the opt-in two-model smoke test.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
	"github.com/distlanglabs/model-optimization-poc/benchmarks/calculator"
	"github.com/distlanglabs/model-optimization-poc/debugger/local"
	"github.com/distlanglabs/model-optimization-poc/harness/opencode"
)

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
	base, err := local.Connect(ctx, port)
	if err != nil {
		return err
	}
	harness, stop, err := opencode.Start(ctx, base, opencode.Access{Files: []string{"calculator.go"}})
	if err != nil {
		return err
	}
	defer stop()
	var e bench.Experiment
	prompts := calculator.Prompts()
	for _, name := range []string{"gpt-6.1-terra", "gpt-6.3-astra"} {
		model := bench.Model{Provider: "openai", Name: name}
		e.Runners = append(e.Runners, bench.Runner{
			ID: name, Model: model, Harness: harness(model), Debugger: local.New(base, model, len(prompts)), Evaluator: calculator.Tests{},
			Project: calculator.Project(), Prompts: prompts,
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
			fmt.Printf("%s %s firstToken=%s firstVisible=%s firstEdit=%s duration=%s\n", r.Model, x.Prompt.ID, value(x.Latency.FirstToken), value(x.Latency.FirstAction), value(x.Latency.FirstEdit), x.Duration.Round(time.Millisecond))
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

func value[T int64 | float64 | time.Duration](p *T) string {
	if p == nil {
		return "unknown"
	}
	switch v := any(*p).(type) {
	case float64:
		return fmt.Sprintf("%.10g", v)
	case time.Duration:
		return v.Round(time.Millisecond).String()
	}
	return fmt.Sprint(*p)
}
