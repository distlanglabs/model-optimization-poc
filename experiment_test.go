package benchmark

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type fake struct {
	t         *testing.T
	id, dir   string
	turns     []Interaction
	snapshots int
}

func (f *fake) Execute(_ context.Context, w *Workspace, p Prompt) (ExecutionResult, error) {
	i := len(f.turns)
	if i == 0 {
		f.dir = w.Directory
	}
	path := filepath.Join(w.Directory, "tasks.txt")
	b, err := os.ReadFile(path)
	if err != nil || string(b) != []string{"", "one\n"}[i] || p.Text != []string{"Append one", "Append two"}[i] || w.SessionID != []string{"", f.id}[i] || f.dir != w.Directory {
		f.t.Fatal("unexpected starting state or prompt")
	}
	f.turns = append(f.turns, Interaction{ID: f.id + p.ID, Prompt: p.Text})
	if i == 0 || f.id == "teacher" {
		err = os.WriteFile(path, []byte([]string{"one\n", "one\ntwo\n"}[i]), 0600)
	}
	return ExecutionResult{SessionID: f.id, Response: "done"}, err
}
func (f *fake) GetSession(_ context.Context, id string) (*Session, error) {
	f.snapshots++
	in, out, cost := int64(20), int64(5), 0.01
	cached, reasoning := int64(10), int64(2)
	return &Session{id, f.turns, Metrics{Input: &in, Output: &out, Cached: &cached, Reasoning: &reasoning, ReportedUSD: &cost}}, nil
}
func (f *fake) GetEvaluation(context.Context, string) (*SessionEvaluation, error) {
	return &SessionEvaluation{"fake", map[string]float64{"verification": 100}}, nil
}

type fileCheck struct{}

func TestTasksContinueAfterFailedCheck(t *testing.T) {
	f := &fake{id: "teacher", t: t}
	r := Runner{ID: f.id, Harness: f, Debugger: f, Project: Project{Files: map[string]string{"tasks.txt": ""}},
		Tasks: []Task{{Prompt{"1", "Append one"}, fileCheck{}}, {Prompt{"2", "Append two"}, fileCheck{}}},
	}
	run, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if run.Executions[0].Check.Passed || !run.Executions[1].Check.Passed || !run.Evaluation.Passed || f.snapshots != 1 {
		t.Fatal("checks must see intermediate files independently")
	}
}

func (fileCheck) Evaluate(_ context.Context, w *Workspace, _ RunRecord) (Evaluation, error) {
	b, err := os.ReadFile(filepath.Join(w.Directory, "tasks.txt"))
	return Evaluation{Name: "file", Passed: string(b) == "one\ntwo\n"}, err
}
func TestExperimentRunsInIsolation(t *testing.T) {
	project := Project{"v1", map[string]string{"tasks.txt": ""}}
	prompts := PromptSeries{{"1", "Append one"}, {"2", "Append two"}}
	var e Experiment
	agents := []*fake{{t: t, id: "teacher"}, {t: t, id: "student"}}
	for _, f := range agents {
		e.Runners = append(e.Runners, Runner{ID: f.id, Model: Model{Provider: "openai", Name: "gpt-6.1-terra"}, Harness: f, Debugger: f, Evaluator: fileCheck{}, Project: project, Prompts: prompts})
	}
	runs, err := e.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || agents[0].dir == agents[1].dir || project.Files["tasks.txt"] != "" {
		t.Fatal("isolation failure")
	}
	for i, r := range runs {
		f := agents[i]
		if _, err := os.Stat(f.dir); !os.IsNotExist(err) {
			t.Fatal("workspace left behind")
		}
		m := r.Session.Metrics
		if m.EstimatedUSD == nil || *m.EstimatedUSD != 0.0000455 || *m.ReportedUSD != 0.01 {
			t.Fatal("unexpected session costs", m)
		}
		if len(r.Executions) != 2 || f.snapshots != 1 || *m.Input != 20 || *m.Output != 5 || r.Assessment.Scores["verification"] != 100 || r.Evaluation.Passed != (i == 0) {
			t.Fatal("unexpected run", r)
		}
		for j, x := range r.Executions {
			if x.SessionID != f.id || x.InteractionID != f.id+prompts[j].ID || x.Prompt != prompts[j] {
				t.Fatal("wrong execution", x)
			}
		}
	}
}
