# Concurrent cache benchmark

How long does a user wait for a sign of progress, a file change and a correct implementation? The two models receive the same [five prompts](cache.go) in order, starting with a fresh Go module and a single `package cache` declaration. Each model keeps its files and conversation across the five stages.

| Stage | What the hidden test exercises |
| --- | --- |
| Basic | Generic keys and values, replacement, deletion, misses and nonpositive capacity |
| LRU | Promotion on reads and updates, eviction order, deletion followed by insertion |
| Expiry | Deadline boundary with an injected clock, expired entry eviction, clearing a TTL |
| Concurrent | Shared and independent keys under concurrent reads, writes and deletes |
| Loading | Overlapping loads, independent keys, cancellation, error propagation and retry |

After each prompt the evaluator copies only `cache.go` into a separate directory, adds [all tests through the current stage](testdata), compiles with `go test -race -c` and runs each test separately in Bubblewrap. A stage passes when all applicable tests pass. A regression is a previously passing check that fails at the next stage. The final suite covers all five checks. The agent never sees hidden test results. A failed check does not stop subsequent prompts.

The tests sample behaviors. They cannot prove O(1) complexity or exclude every race. The race detector checks the schedules exercised by the tests. A build failure counts as failure of every applicable check. Agent-authored tests are optional and excluded from grading.

## Reproduce

Use the [calculator prerequisites](../../README.md#optional-live-calculator-comparison) plus a Linux Go installation with race support, GCC and a merged `/usr` layout. The local Agent Debugger must be running on loopback for live runs. A live comparison sends prompts to the configured model provider and can incur charges.

```sh
# From the repository root: validate sandbox isolation and grading without inference.
TEST_SANDBOX=1 go test -count=1 ./benchmarks/cache

# Three paired rounds, 30 prompts. Use -rounds 1 for a single pair.
go run ./cmd/cache -port 4817 -rounds 3 > cache.jsonl

# Rebuild the Markdown table offline from the sanitized records.
go run ./cmd/cache -report cache.jsonl
```

The command alternates which model goes first each round. Each prompt has a three-minute limit. Agents can read and edit `cache.go` and `cache_test.go` and run only `sh check`, a separate sandboxed Go test command. Both test sandboxes run without the host home directory or network access. Hidden evaluation has a one-minute limit per stage, with a six-second limit per test binary. The public output excludes session IDs, generated code, model text, auth data and tool payloads. JSONL durations are nanoseconds; a missing observation is `null`. Keep raw debugger data private.

Each finished session writes one JSONL record. If execution stops after the first complete record, use `go run ./cmd/cache -start 2 >> cache.jsonl` to resume from the second slot. Keep `-rounds` unchanged. Rebuild the combined report with `-report`. A recovered tool error can mark a debugger interaction as `error` even when the agent finishes successfully. The client checks for a successful last model call in each recorded interaction. Hidden tests determine correctness.

## Reading the report

Values are medians with `[minimum–maximum]`. Prompt metrics pool all prompts for each model; stage rows compare the same prompt across runs. Run times and usage are per five-prompt session. Pass and regression counts are totals. Missing timing samples are omitted and coverage is shown when incomplete.

| Measure | Source and interpretation |
| --- | --- |
| First token | Agent Debugger `first_token_latency_ms` on the earliest model call in the interaction, only when `first_token_at` is present. This can precede user-visible text. |
| First visible output | From CLI launch to the first nonblank stdout/stderr output other than the model banner. A proxy for visible progress in the CLI; rendering and buffering can differ in the TUI. |
| First edit | From the debugger's interaction start to completion of the first successful file edit, write or patch, including agent tests. |
| Longest quiet interval | Largest gap between visible CLI output bursts, including initial and trailing waits. |
| Model and tool spans | Separate sums of debugger step durations per prompt. Model steps can include tool time. These spans overlap and must not be added. |
| Output tokens/s | Recorded output tokens divided by summed model spans. Includes waiting within those spans, so this is an effective rate. |
| Prompt and run time | Wall time of each CLI command, including agent-triggered tests. Run time sums the five commands, excluding hidden checks and server startup. |
| Cost | [Versioned rates](../../README.md#how-cost-is-estimated) applied once to the final debugger snapshot. Estimated cost per passing stage divides all run costs by all passed stages, including spending on failed attempts in the numerator. |
