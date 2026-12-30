package local

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	bench "github.com/distlanglabs/model-optimization-poc"
)

func TestTimingFromDebugger(t *testing.T) {
	// The plugin can finalize tools before the corresponding model step.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"session":{"id":"s","interactions":[{"id":"i","prompt":"p","status":"error","started_at":"2026-01-01T00:00:00.000Z","steps":[
		 {"kind":"tool_call","tool_name":"patch","status":"error","duration_ms":10,"ended_at":"2026-01-01T00:00:01.100Z"},
		 {"kind":"llm_call","provider":"p","model":"m","status":"success","ended_at":"2026-01-01T00:00:01.700Z","started_at":"2026-01-01T00:00:01.200Z","duration_ms":500,"output_tokens":50,"first_token_at":"2026-01-01T00:00:01.400Z","first_token_latency_ms":200},
		 {"kind":"tool_call","tool_name":"patch","status":"success","duration_ms":20,"ended_at":"2026-01-01T00:00:01.720Z"},
		 {"kind":"llm_call","provider":"p","model":"m","status":"success","ended_at":"2026-01-01T00:00:01.100Z","started_at":"2026-01-01T00:00:00.100Z","duration_ms":1000,"output_tokens":100,"first_token_at":"2026-01-01T00:00:00.200Z","first_token_latency_ms":100}
		]}]}}`)
	}))
	defer server.Close()
	d := New(server.URL, bench.Model{Provider: "p", Name: "m"}, 1)
	s, err := d.GetSession(context.Background(), "s")
	if err != nil {
		t.Fatal(err)
	}
	v := s.Interactions[0].Timing
	if *v.FirstToken != 100*time.Millisecond || *v.FirstEdit != 1720*time.Millisecond || *v.ModelDuration != 1500*time.Millisecond || *v.ToolDuration != 30*time.Millisecond || *v.OutputPerSecond != 100 || s.Metrics.ToolCalls != 2 {
		t.Fatalf("unexpected debugger timing: %+v", v)
	}
}

func TestMissingFirstToken(t *testing.T) {
	zero := int64(0)
	got := timing(time.Now(), []step{{Kind: "llm_call", TTFT: &zero}})
	if got.FirstToken != nil || got.ModelDuration != nil || got.FirstEdit != nil || got.OutputPerSecond != nil {
		t.Fatal("absent observations must stay unknown")
	}
}

func TestUnfinishedOrFailedCall(t *testing.T) {
	var s snapshot
	if err := json.Unmarshal([]byte(`{"interactions":[{"status":"error","steps":[
		{"kind":"llm_call","status":"success","ended_at":"2026-01-01T00:00:01Z"},
		{"kind":"llm_call","status":"error","ended_at":"2026-01-01T00:00:02Z"}
	]}]}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.complete(1) {
		t.Fatal("failed final call accepted")
	}
	s.Interactions[0].Steps[1].Status = "success"
	if !s.complete(1) || s.complete(2) {
		t.Fatal("wrong interaction count or recovery status")
	}
	s.Interactions[0].Steps[1].Ended = time.Time{}
	if s.complete(1) {
		t.Fatal("unfinished call accepted")
	}
}
