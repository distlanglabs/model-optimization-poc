// Command cache runs a five-stage cache benchmark and emits sanitized JSONL.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
	"github.com/distlanglabs/model-optimization-poc/benchmarks/cache"
	"github.com/distlanglabs/model-optimization-poc/debugger/local"
	"github.com/distlanglabs/model-optimization-poc/harness/opencode"
)

type turn struct {
	Stage    string
	Duration time.Duration
	Timing   bench.Latency
	Check    *bench.Evaluation
}
type result struct {
	Round   int
	Model   string
	Pricing string
	Metrics bench.Metrics
	Turns   []turn
}

func main() {
	port := flag.Uint("port", 4817, "local debugger port")
	rounds := flag.Int("rounds", 3, "paired rounds")
	start := flag.Int("start", 1, "first run to execute (1-based across all rounds)")
	report := flag.String("report", "", "summarize previously saved JSONL offline")
	flag.Parse()
	if *report != "" {
		if err := summarize(*report, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(*port, *rounds, *start); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(port uint, rounds, start int) error {
	if rounds < 1 || start < 1 || start > 2*rounds {
		return fmt.Errorf("invalid round count or starting run")
	}
	ctx := context.Background()
	base, err := local.Connect(ctx, port)
	if err != nil {
		return err
	}
	build, err := os.MkdirTemp("", "cache-build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(build)
	harness, stop, err := opencode.Start(ctx, base, opencode.Access{Files: []string{"cache.go", "cache_test.go"}, Check: true})
	if err != nil {
		return err
	}
	defer stop()
	tasks := cache.Tasks(build)
	names := []string{"gpt-6.1-terra", "gpt-6.3-astra"}
	var rows []result
	for round := 1; round <= rounds; round++ {
		for i, name := range names {
			if 2*(round-1)+i+1 < start {
				continue
			}
			model := bench.Model{Provider: "openai", Name: name}
			r := bench.Runner{ID: fmt.Sprintf("%s-%d", name, round), Project: cache.Project(), Tasks: tasks, Model: model, Harness: harness(model), Debugger: local.New(base, model, len(tasks))}
			rec, err := r.Run(ctx)
			if err != nil {
				return fmt.Errorf("%s: %w", r.ID, err)
			}
			row := result{Round: round, Model: name, Metrics: rec.Session.Metrics}
			if rec.Model.Pricing != nil {
				row.Pricing = rec.Model.Pricing.Version
			}
			for _, x := range rec.Executions {
				row.Turns = append(row.Turns, turn{x.Prompt.ID, x.Duration, x.Latency, x.Check})
			}
			if err := json.NewEncoder(os.Stdout).Encode(row); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		names[0], names[1] = names[1], names[0]
	}
	return reportRows(rows, os.Stderr)
}
