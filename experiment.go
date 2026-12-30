package benchmark

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Harness interface {
	Execute(context.Context, *Workspace, Prompt) (ExecutionResult, error)
}
type AgentDebugger interface {
	GetSession(context.Context, string) (*Session, error)
	GetEvaluation(context.Context, string) (*SessionEvaluation, error)
}
type Evaluator interface {
	Evaluate(context.Context, *Workspace, RunRecord) (Evaluation, error)
}

type Prompt struct{ ID, Text string }
type PromptSeries []Prompt
type Task struct {
	Prompt    Prompt
	Evaluator Evaluator
}
type Model struct {
	Provider, Name, Revision, AdapterChecksum string
	Pricing                                   *Pricing
}

func (m Model) String() string { return m.Provider + "/" + m.Name }

// Project holds a small, in-memory fixture. Each runner materializes its own copy.
type Project struct {
	Revision string
	Files    map[string]string
}
type Workspace struct{ Directory, SessionID string }
type ExecutionResult struct {
	Prompt                             Prompt
	SessionID, InteractionID, Response string
	Duration                           time.Duration
	Latency                            Latency
	Check                              *Evaluation
}
type Metrics struct {
	Input, Output, Cached, Reasoning *int64
	ReportedUSD, EstimatedUSD        *float64
	ToolCalls                        int
}
type Interaction struct {
	ID, Prompt string
	Timing     ModelTiming
}
type Session struct {
	ID           string
	Interactions []Interaction
	Metrics      Metrics
}
type SessionEvaluation struct {
	Version string
	Scores  map[string]float64
}
type Evaluation struct {
	Name   string
	Passed bool
	Checks map[string]bool
}
type RunRecord struct {
	ID, Harness, Revision, Policy string
	Model                         Model
	Executions                    []ExecutionResult
	Session                       *Session
	Assessment                    *SessionEvaluation
	Evaluation                    Evaluation
}
type Runner struct {
	ID        string
	Model     Model
	Harness   Harness
	Debugger  AgentDebugger
	Evaluator Evaluator
	Project   Project
	Prompts   PromptSeries
	Tasks     []Task
}
type Experiment struct{ Runners []Runner }

func (e Experiment) Run(ctx context.Context) ([]RunRecord, error) {
	var records []RunRecord
	for _, r := range e.Runners {
		record, err := r.Run(ctx)
		records = append(records, record)
		if err != nil {
			return records, fmt.Errorf("%s: %w", r.ID, err)
		}
	}
	return records, nil
}

func (r Runner) Run(ctx context.Context) (record RunRecord, err error) {
	record = RunRecord{ID: r.ID, Harness: fmt.Sprintf("%T", r.Harness), Model: r.Model.withPricing(), Revision: r.Project.Revision, Policy: "continuous"}
	dir, err := os.MkdirTemp("", "benchmark-")
	if err != nil {
		return record, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	w := &Workspace{Directory: dir}
	for name, body := range r.Project.Files {
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return record, errors.New("invalid fixture filename")
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			return record, err
		}
	}
	if len(r.Tasks) > 0 && len(r.Prompts) > 0 {
		return record, errors.New("choose tasks or prompts")
	}
	for _, task := range r.Tasks {
		if task.Evaluator == nil {
			return record, fmt.Errorf("task %s: missing evaluator", task.Prompt.ID)
		}
		r.Prompts = append(r.Prompts, task.Prompt)
	}
	if len(r.Prompts) == 0 {
		return record, errors.New("empty prompt series")
	}
	if r.Evaluator == nil && len(r.Tasks) == 0 {
		return record, errors.New("missing evaluator")
	}
	for i, p := range r.Prompts {
		if err := ctx.Err(); err != nil {
			return record, err
		}
		start := time.Now()
		x, err := r.Harness.Execute(ctx, w, p)
		if err != nil {
			return record, fmt.Errorf("prompt %s: %w", p.ID, err)
		}
		if x.SessionID == "" || w.SessionID != "" && x.SessionID != w.SessionID {
			return record, errors.New("missing or changed session")
		}
		w.SessionID = x.SessionID
		x.Prompt = p
		x.Duration = time.Since(start)
		record.Executions = append(record.Executions, x)
		if len(r.Tasks) > 0 {
			check, err := r.Tasks[i].Evaluator.Evaluate(ctx, w, record)
			if err != nil {
				return record, fmt.Errorf("check %s: %w", p.ID, err)
			}
			record.Executions[i].Check = &check
			record.Evaluation = check
		}
	}
	record.Session, err = r.Debugger.GetSession(ctx, w.SessionID)
	if err != nil {
		return record, err
	}
	s := record.Session
	if s == nil || s.ID != w.SessionID || len(s.Interactions) != len(record.Executions) {
		return record, errors.New("incomplete session")
	}
	seen := map[string]bool{}
	for i, v := range s.Interactions {
		x := &record.Executions[i]
		if v.ID == "" || seen[v.ID] || v.Prompt != x.Prompt.Text || x.InteractionID != "" && x.InteractionID != v.ID {
			return record, errors.New("interaction mismatch")
		}
		seen[v.ID] = true
		x.InteractionID = v.ID
		x.Latency.ModelTiming = v.Timing
	}
	s.Metrics.EstimatedUSD = record.Model.Pricing.Estimate(s.Metrics)
	record.Assessment, err = r.Debugger.GetEvaluation(ctx, s.ID)
	if err != nil {
		return record, err
	}
	if r.Evaluator != nil {
		record.Evaluation, err = r.Evaluator.Evaluate(ctx, w, record)
	}
	return record, err
}
