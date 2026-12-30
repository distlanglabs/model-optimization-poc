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

## Results, 2026-12-30

Both models passed every stage in three scored runs. Median time to first visible CLI output differed by just 26 ms. Terra made its first edit 7.4 seconds earlier at the median, and its median five-stage run took 61 seconds less. The largest difference in median stage time was on loading and cancellation. These results describe this task and environment only.

### Correctness and latency

Timings are seconds, shown as median [minimum–maximum]. Each column covers 15 prompts across three runs. Each stage row covers three attempts.

| Metric | GPT-6.1 Terra | GPT-6.3 Astra |
| --- | ---: | ---: |
| Final suites passed | 3/3 | 3/3 |
| Stages passed | 15/15 | 15/15 |
| Checks passed with `-race` | 45/45 | 45/45 |
| Regressions | 0 | 0 |
| First model token | 1.285 [0.932–2.125] | 2.383 [1.417–3.652] |
| First visible output | 5.475 [1.627–15.110] | 5.449 [3.286–28.338] |
| First edit | 10.141 [6.801–17.827] | 17.548 [8.744–28.240] |
| Longest quiet interval | 9.868 [5.996–15.110] | 17.341 [7.264–28.338] |
| Model spans | 24.398 [13.987–33.800] | 30.756 [23.162–48.250] |
| Tool spans | 3.211 [2.733–5.260] | 4.063 [3.600–6.885] |
| Prompt | 24.514 [14.417–33.931] | 31.537 [23.292–48.376] |
| Basic | 15.171 [14.417–16.195] | 31.537 [30.231–34.198] |
| LRU | 16.002 [14.484–26.531] | 24.936 [23.292–25.752] |
| Expiry | 31.281 [24.514–32.923] | 37.696 [37.179–40.527] |
| Concurrent | 26.248 [18.917–33.822] | 27.190 [25.889–30.070] |
| Loading | 27.572 [22.014–33.931] | 46.313 [45.187–48.376] |
| Five-stage run | 107.43 [103.19–143.40] | 168.43 [168.20–171.74] |

### Usage and cost

| Metric | GPT-6.1 Terra | GPT-6.3 Astra |
| --- | ---: | ---: |
| Effective output tokens/s per prompt | 30.423 [12.403–39.870] | 30.127 [18.926–35.407] |
| Input tokens/run | 83,626 [80,207–136,769] | 119,836 [113,317–123,580] |
| Cached tokens/run | 75,953 [74,561–126,127] | 109,471 [102,220–112,579] |
| Output tokens/run | 3,434 [2,730–4,796] | 5,083 [4,837–5,293] |
| Reasoning tokens/run | 765 [376–872] | 210 [185–329] |
| Tool calls/run | 14 [14–20] | 17 [17–18] |
| Estimated USD/run | 0.03052 [0.02738–0.04475] | 0.34038 [0.32859–0.35792] |
| Estimated USD/passing stage | 0.00684 | 0.06846 |

Scored order: Terra then Astra, Astra then Terra, Terra then Astra. During round one the original client rejected an Astra session after a recovered read error, before it saved the hidden test results. We corrected the completion check, restarted the server and reran that slot. The excluded attempt added an estimated $0.332 to the six scored runs' $1.130. Rates use `openai-12965c3376e6`; provider charges are unknown. We verified token counts, tool counts, first-token and first-edit timings and cost calculations against the local debugger database.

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
