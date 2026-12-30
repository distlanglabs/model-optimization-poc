package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
)

func TestReport(t *testing.T) {
	cost := 0.25
	row := result{Model: "fake", Metrics: bench.Metrics{EstimatedUSD: &cost}, Turns: []turn{
		{Stage: "A", Duration: time.Second, Check: &bench.Evaluation{Passed: true, Checks: map[string]bool{"A": true}}},
		{Stage: "B", Duration: 2 * time.Second, Check: &bench.Evaluation{Checks: map[string]bool{"A": false, "B": true}}},
	}}
	var out bytes.Buffer
	if err := reportRows([]result{row}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Stages passed | 1/2", "Checks passed with -race | 2/3", "Regressions | 1", "unknown (0/2)", "1.500 [1.000–2.000]", "Estimated USD/passing stage | 0.25000"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}
