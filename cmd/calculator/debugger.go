package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
)

type debugger struct {
	base  string
	model bench.Model
}

const sessions = "/agent-debugger/v1/sessions/"

func (d debugger) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", d.base+path, nil)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("debugger request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("debugger HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type snapshot struct {
	ID           string
	Input        *int64   `json:"input_tokens"`
	Output       *int64   `json:"output_tokens"`
	Cached       *int64   `json:"cached_tokens"`
	Reasoning    *int64   `json:"reasoning_tokens"`
	Cost         *float64 `json:"total_cost_usd"`
	Interactions []struct {
		ID, Prompt, Status string
		Steps              []struct{ Kind, Provider, Model string }
	}
}

func (s snapshot) complete() bool {
	if len(s.Interactions) != len(prompts) {
		return false
	}
	for _, i := range s.Interactions {
		if i.Status != "success" {
			return false
		}
		found := false
		for _, step := range i.Steps {
			if step.Kind == "llm_call" {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (d debugger) GetSession(ctx context.Context, id string) (*bench.Session, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		var res struct{ Session snapshot }
		err := d.get(ctx, sessions+id, &res)
		s := res.Session
		if err == nil && s.complete() {
			if s.Cost != nil && *s.Cost == 0 {
				s.Cost = nil
			}
			result := &bench.Session{ID: s.ID, Metrics: bench.Metrics{Input: s.Input, Output: s.Output, Cached: s.Cached, Reasoning: s.Reasoning, ReportedUSD: s.Cost}}
			for _, i := range s.Interactions {
				result.Interactions = append(result.Interactions, bench.Interaction{ID: i.ID, Prompt: i.Prompt})
				for _, step := range i.Steps {
					if step.Kind == "llm_call" && (step.Provider != d.model.Provider || step.Model != d.model.Name) {
						return nil, errors.New("recorded model differs from requested model")
					}
					if step.Kind == "tool_call" {
						result.Metrics.ToolCalls++
					}
				}
			}
			return result, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("incomplete debugger snapshot (%d turns, %v)", len(s.Interactions), err)
		case <-time.After(150 * time.Millisecond):
		}
	}
}

func (d debugger) GetEvaluation(ctx context.Context, id string) (*bench.SessionEvaluation, error) {
	var res struct {
		Version    string `json:"evaluator_version"`
		Evaluation bench.SessionEvaluation
	}
	if err := d.get(ctx, sessions+id+"/evaluation", &res); err != nil {
		return nil, err
	}
	res.Evaluation.Version = res.Version
	if _, ok := res.Evaluation.Scores["verification"]; !ok || res.Version == "" {
		return nil, errors.New("missing verification assessment")
	}
	return &res.Evaluation, nil
}
