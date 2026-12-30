package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"time"
)

func summarize(path string, out io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	var rows []result
	for {
		var r result
		err := dec.Decode(&r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		rows = append(rows, r)
	}
	return reportRows(rows, out)
}

type samples []float64

func (s samples) describe(digits int) string {
	if len(s) == 0 {
		return "unknown"
	}
	sort.Float64s(s)
	n := len(s)
	median := (s[(n-1)/2] + s[n/2]) / 2
	return fmt.Sprintf("%.*f [%.*f–%.*f]", digits, median, digits, s[0], digits, s[n-1])
}

type stats struct {
	runs, passed, total, regressions, checks, checksPassed, final int
	latencies                                                     map[string]samples
	cost, elapsed, input, cached, output, reasoning, tools        samples
}

func (s *stats) add(r result) {
	s.runs++
	var duration time.Duration
	var prev map[string]bool
	for _, x := range r.Turns {
		s.total++
		duration += x.Duration
		if x.Check.Passed {
			s.passed++
		}
		for name, passed := range x.Check.Checks {
			s.checks++
			if passed {
				s.checksPassed++
			} else if prev[name] {
				s.regressions++
			}
		}
		prev = x.Check.Checks
		l := x.Timing
		for name, d := range map[string]*time.Duration{
			"First token": l.FirstToken, "First visible output": l.FirstAction,
			"First edit": l.FirstEdit, "Longest quiet interval": l.LongestGap,
			"Model spans": l.ModelDuration, "Tool spans": l.ToolDuration,
			"Prompt": &x.Duration, x.Stage: &x.Duration,
		} {
			if d != nil {
				s.latencies[name] = append(s.latencies[name], d.Seconds())
			}
		}
		if l.OutputPerSecond != nil {
			s.latencies["Output tokens/s"] = append(s.latencies["Output tokens/s"], *l.OutputPerSecond)
		}
	}
	if r.Turns[len(r.Turns)-1].Check.Passed {
		s.final++
	}
	s.elapsed = append(s.elapsed, duration.Seconds())
	m := r.Metrics
	for dst, value := range map[*samples]*int64{&s.input: m.Input, &s.output: m.Output, &s.cached: m.Cached, &s.reasoning: m.Reasoning} {
		if value != nil {
			*dst = append(*dst, float64(*value))
		}
	}
	s.tools = append(s.tools, float64(m.ToolCalls))
	if m.EstimatedUSD != nil {
		s.cost = append(s.cost, *m.EstimatedUSD)
	}
}

func reportRows(rows []result, out io.Writer) error {
	if len(rows) == 0 {
		return errors.New("no completed runs")
	}
	var models []string
	statsByModel := map[string]*stats{}
	var stages []string
	for _, t := range rows[0].Turns {
		stages = append(stages, t.Stage)
	}
	for _, r := range rows {
		if len(r.Turns) == 0 || len(r.Turns) != len(stages) || r.Pricing != rows[0].Pricing {
			return errors.New("incomplete run or mixed pricing versions")
		}
		for i, t := range r.Turns {
			if t.Check == nil || t.Stage != stages[i] || len(t.Check.Checks) != i+1 {
				return errors.New("inconsistent stage data")
			}
		}
		if _, ok := statsByModel[r.Model]; !ok {
			statsByModel[r.Model] = &stats{latencies: map[string]samples{}}
			models = append(models, r.Model)
		}
		statsByModel[r.Model].add(r)
	}
	line := func(label string, get func(*stats) string) {
		fmt.Fprintf(out, "| %s |", label)
		for _, m := range models {
			fmt.Fprintf(out, " %s |", get(statsByModel[m]))
		}
		fmt.Fprintln(out)
	}
	fmt.Fprint(out, "| Metric |")
	for _, m := range models {
		fmt.Fprintf(out, " %s |", m)
	}
	fmt.Fprintln(out)
	line("---", func(*stats) string { return "---:" })
	line("Final suites passed", func(s *stats) string { return fmt.Sprintf("%d/%d", s.final, s.runs) })
	line("Stages passed", func(s *stats) string { return fmt.Sprintf("%d/%d", s.passed, s.total) })
	line("Checks passed with -race", func(s *stats) string { return fmt.Sprintf("%d/%d", s.checksPassed, s.checks) })
	line("Regressions", func(s *stats) string { return fmt.Sprint(s.regressions) })
	for _, name := range append([]string{"First token", "First visible output", "First edit", "Longest quiet interval", "Model spans", "Tool spans", "Output tokens/s", "Prompt"}, stages...) {
		label := name
		if name != "Output tokens/s" {
			label += " (s)"
		}
		line(label, func(s *stats) string {
			v := s.latencies[name]
			want := s.total
			for _, stage := range stages {
				if stage == name {
					want = s.runs
				}
			}
			text := v.describe(3)
			if len(v) != want {
				text += fmt.Sprintf(" (%d/%d)", len(v), want)
			}
			return text
		})
	}
	line("Run time (s)", func(s *stats) string { return s.elapsed.describe(2) })
	line("Input tokens", func(s *stats) string { return s.input.describe(0) })
	line("Cached tokens", func(s *stats) string { return s.cached.describe(0) })
	line("Output tokens", func(s *stats) string { return s.output.describe(0) })
	line("Reasoning tokens", func(s *stats) string { return s.reasoning.describe(0) })
	line("Tool calls", func(s *stats) string { return s.tools.describe(0) })
	line("Estimated USD/run", func(s *stats) string { return s.cost.describe(5) })
	line("Estimated USD/passing stage", func(s *stats) string {
		if len(s.cost) != s.runs || s.passed == 0 {
			return "unknown"
		}
		var total float64
		for _, c := range s.cost {
			total += c
		}
		return fmt.Sprintf("%.5f", total/float64(s.passed))
	})
	return nil
}
