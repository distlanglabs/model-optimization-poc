package local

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
	count int
}

func New(base string, model bench.Model, count int) bench.AgentDebugger {
	return debugger{base, model, count}
}
func Connect(ctx context.Context, port uint) (string, error) {
	d := debugger{base: fmt.Sprintf("http://127.0.0.1:%d", port)}
	var health struct{ Service, Mode string }
	if err := d.get(ctx, "/health", &health); err != nil || health.Service != "distlang-agent-debugger" || health.Mode != "local" {
		return "", errors.New("local debugger unavailable")
	}
	return d.base, nil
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
		Started            time.Time `json:"started_at"`
		Steps              []step
	}
}

type step struct {
	Kind, Provider, Model string
	Status                string
	Tool                  string    `json:"tool_name"`
	Ended                 time.Time `json:"ended_at"`
	Started               string    `json:"started_at"`
	First                 *string   `json:"first_token_at"`
	TTFT                  *int64    `json:"first_token_latency_ms"`
	Duration              *int64    `json:"duration_ms"`
	Output                int64     `json:"output_tokens"`
}

func timing(begin time.Time, steps []step) bench.ModelTiming {
	var t bench.ModelTiming
	var start string
	var tokens int64
	var model, tools time.Duration
	var missingModel, missingTool bool
	for _, s := range steps {
		edit := s.Kind == "file_edit" || s.Kind == "tool_call" && (s.Tool == "patch" || s.Tool == "edit" || s.Tool == "write" || s.Tool == "apply_patch")
		if edit && s.Status == "success" && !begin.IsZero() && !s.Ended.Before(begin) {
			d := s.Ended.Sub(begin)
			if t.FirstEdit == nil || d < *t.FirstEdit {
				t.FirstEdit = &d
			}
		}
		switch s.Kind {
		case "llm_call":
			if start == "" || s.Started < start {
				start = s.Started
				t.FirstToken = nil
				if s.First != nil && s.TTFT != nil {
					v := time.Duration(*s.TTFT) * time.Millisecond
					t.FirstToken = &v
				}
			}
			if s.Duration == nil {
				missingModel = true
				continue
			}
			model += time.Duration(*s.Duration) * time.Millisecond
			tokens += s.Output
		case "tool_call":
			if s.Duration == nil {
				missingTool = true
				continue
			}
			tools += time.Duration(*s.Duration) * time.Millisecond
		}
	}
	if !missingModel && model > 0 {
		t.ModelDuration = &model
		rate := float64(tokens) / model.Seconds()
		t.OutputPerSecond = &rate
	}
	if !missingTool {
		t.ToolDuration = &tools
	}
	return t
}

func (s snapshot) complete(count int) bool {
	if len(s.Interactions) != count {
		return false
	}
	for _, i := range s.Interactions {
		// The recorder marks a turn as error even if a failed read was
		// followed by a successful retry. Grade the resulting files separately.
		if i.Status != "success" && i.Status != "error" {
			return false
		}
		var last *step
		for j := range i.Steps {
			call := &i.Steps[j]
			if call.Kind != "llm_call" {
				continue
			}
			if call.Ended.IsZero() {
				return false
			}
			if last == nil || call.Ended.After(last.Ended) {
				last = call
			}
		}
		if last == nil || last.Status != "success" {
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
		if err == nil && s.complete(d.count) {
			if s.Cost != nil && *s.Cost == 0 {
				s.Cost = nil
			}
			result := &bench.Session{ID: s.ID, Metrics: bench.Metrics{Input: s.Input, Output: s.Output, Cached: s.Cached, Reasoning: s.Reasoning, ReportedUSD: s.Cost}}
			for _, i := range s.Interactions {
				result.Interactions = append(result.Interactions, bench.Interaction{ID: i.ID, Prompt: i.Prompt, Timing: timing(i.Started, i.Steps)})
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
