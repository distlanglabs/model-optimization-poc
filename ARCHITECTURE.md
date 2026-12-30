# Benchmark architecture

The first goal is to compare two coding agents on the same work. The benchmark is written in Go. LoRA training is a separate, later step that can consume selected run records and produce an adapter for a new experiment.

## First step: one offline Go test (implemented)

`TestExperimentRunsInIsolation` uses temporary directories and in-memory fakes for all three interfaces below.

1. Create a fixture project containing an empty `tasks.txt`. Give both runners the same two prompts: “Append `one`” and “Append `two`”.
2. Run the teacher and student sequentially in separate copies of the fixture. Each fake harness should see an empty file at the start and `one` before the second prompt. Give each runner its own session with two interactions.
3. Have the teacher append both lines. Have the student report success but skip the second edit. Return the same high debugger score for both sessions.
4. Have the evaluator read the final file and require exactly `one\ntwo\n`. Collect both records before cleaning up the workspaces.

**Done when `go test ./...` verifies:**

- Both runners received the prompts in order. The original fixture stayed empty.
- Each record links two executions to the correct interactions in one session. Its token and cost totals match the final session snapshot counted once.
- The teacher passes and the student fails the file check despite identical debugger scores. A failed check is a valid benchmark result.
- Temporary workspaces are removed. No network, model credentials, database, or running debugger is required.

## Three interfaces

These contracts are defined in [experiment.go](experiment.go). The remaining types are concrete structs.

```go
type Harness interface {
    Execute(ctx context.Context, workspace *Workspace, prompt Prompt) (ExecutionResult, error)
}

type AgentDebugger interface {
    GetSession(ctx context.Context, sessionID string) (*Session, error)
    GetEvaluation(ctx context.Context, sessionID string) (*SessionEvaluation, error)
}

type Evaluator interface {
    Evaluate(ctx context.Context, workspace *Workspace, run RunRecord) (Evaluation, error)
}
```

| Interface | Responsibility | First real implementation |
| --- | --- | --- |
| `Harness` | Execute a prompt with the configured model and return the response and session identifiers. | OpenCode |
| `AgentDebugger` | Read recorded interactions, usage and versioned execution scores. | Distlang's local SQLite-backed HTTP API |
| `Evaluator` | Independently check what the agent accomplished. | Project tests, later the official SWE-bench evaluator |

The plugin records sessions during execution. The runner reads them through `AgentDebugger`, keeping the benchmark independent of the dashboard and SQLite schema.

## How a run works

```text
Experiment
  ├── Teacher runner → workspace A → run record A
  └── Student runner → workspace B → run record B

Inside each runner:
  Project → fresh workspace → Harness executes PromptSeries
                                ├── session IDs → AgentDebugger → metrics and scores
                                └── final files → Evaluator     → correctness
```

- `Experiment` coordinates a list of runners. Teacher and student are labels for this comparison. The same structure can compare an unmodified student against several adapters.
- `Runner` binds a harness, debugger, project, ordered `PromptSeries`, and evaluators. It prepares the workspace, executes the series, collects observations, runs checks, and cleans up even on error.
- `Project` describes the starting source and revision. `Workspace` is one runner's mutable copy. Use a local fixture first; pin a commit for repository experiments.
- `Model` identifies the provider, model name, and optional revision and adapter checksum. Keep configured identity distinct from any evidence of the weights actually served.
- `Prompt` has a stable ID and text. Start with continuous execution: preserve both files and conversation within one series, and reset both between runners. Record that choice. Later experiments can reset conversation only, or reset both after every prompt.

## What to record

`RunRecord` holds the run ID, harness and model configuration, starting project revision, session policy, ordered executions, observations keyed by session ID, and independent evaluation results.

Each `ExecutionResult` links a prompt to its response, elapsed time, session ID and interaction ID. For shared sessions, fetch the final snapshot once per distinct session after the series. Store input, output, cached and reasoning tokens, tool calls, cost, and evaluator version alongside the scores. Preserve missing measurements as unknown.

`Runner` copies the rates, version and source into `RunRecord.Model.Pricing`. Set `Model.Pricing` to override the embedded provider/model lookup for an experiment. An override replaces all three rates. `Metrics.ReportedUSD` comes from the debugger; `Metrics.EstimatedUSD` uses the final session totals once. The local debugger uses zero for unavailable reported cost, so the calculator displays that value as unknown. Missing token counts or missing pricing also leave the estimate unknown.

Keep execution quality and task correctness separate. A high debugger score can help rank verified demonstrations later. Only the independent evaluator decides whether the task passed. An unavailable debugger or a crashed test command should be recorded as an infrastructure error, distinct from an incorrect patch.

## After the offline test

The [calculator command](cmd/calculator) assigns a random session ID per runner and matches recorded interactions by order and exact prompt text. A single OpenCode server keeps plugin state across prompts. The debugger client waits up to five seconds for both successful interactions with model calls. It checks reported provider and model names. Raw responses are omitted. The current runner supports one session and one independent check per run, and returns partial records with an error on infrastructure failure.

Then run one public SWE-bench pilot task with the official evaluator. Keep pilot tasks separate from held-out evaluation and check trajectory completeness before preparing any training data.
