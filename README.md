# Distlang Model Optimization POC

**How many successful teacher executions does a smaller coding model need to reach 90% of the teacher's success rate on unseen tasks in the same repository, and at what cost?**

The Go runner compares coding agents on a calculator and a [five-stage concurrent cache](benchmarks/cache/README.md). Repository specialization, training and held-out evaluation are still proposed experiments.

## Start here

With Go 1.21 or later, run `go test ./...` offline. [TestExperimentRunsInIsolation](experiment_test.go) gives two fake agents the same prompts in separate workspaces. Both receive high debugger scores, but only one produces the correct file. See [architecture](ARCHITECTURE.md) for the three interfaces.

### Concurrent cache and latency

The [cache benchmark](benchmarks/cache/README.md) asks each model to evolve a generic cache through LRU eviction, expiration, concurrency and request deduplication. It repeats hidden tests under the race detector after every prompt. Agent Debugger supplies model first-token latency, time to first edit, model and tool durations, and token counts. The CLI supplies time to visible output, silence between updates and elapsed time.

Both models passed 15/15 stages. Median first visible output was about 5.5 seconds for each. Median time to first edit was 10.1 seconds for Terra and 17.5 seconds for Astra. [Full results and ranges](benchmarks/cache/README.md#results-2026-12-30).

### Optional live calculator comparison

This uses real model access and may incur charges. The tested setup uses Linux, Bubblewrap (`bwrap` with user namespaces enabled), OpenCode 2.7.0 already signed in with access to both models, and a **separately running local Distlang Agent Debugger**. The standalone debugger is currently unpublished, so the live test requires access to a local build. Start it on loopback with a disposable SQLite database outside this checkout. No Distlang account is needed.

```sh
TEST_SANDBOX=1 go test -count=1 ./cmd/calculator
go run ./cmd/calculator -port 4817
```

The first command checks the sandbox against an empty file and a reference solution. The second runs [two prompts](benchmarks/calculator/calculator.go) per model: implement addition and subtraction, then add multiplication and division with zero handling. Each model gets a fresh directory and continuous session. Independent Go tests run after the second prompt inside Bubblewrap with no network or host home directory.

OpenCode uses its existing local sign-in. Do not put tokens or configuration in this repository. The runner starts a password-protected loopback server with a temporary configuration and limits agent file access to `calculator.go`. With `@distlang/opencode-plugin@0.4.1`, setting `DISTLANG_BIN=/usr/bin/false` in the child processes blocks Distlang CLI authentication and upload, triggering local fallback. This workaround depends on that plugin version. Inference still contacts the model provider. OpenCode and the debugger may retain local sessions. Keep their data private; share only aggregate results.

### Calculator smoke test, 2026-12-30

| Model | Go tests | Prompt time | Input tokens | Cached tokens | Output tokens | Tool calls | Estimated USD |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| GPT-6.1 Terra | Pass | 13.512 s | 10,648 | 8,576 | 277 | 4 | $0.0038858 |
| GPT-6.3 Astra | Pass | 15.638 s | 11,293 | 8,822 | 219 | 3 | $0.0320568 |

One sandboxed pricing run per model, Terra first (six model calls), then Astra (five). Time sums the two OpenCode commands, excluding independent tests. Input totals include cached tokens. The debugger recorded zero reasoning tokens and a verification score of 65/100 for each session. Both agents were told to leave testing to the evaluator. Neither provider-reported cost was available. This small task checks the integration and cannot establish a general model ranking.

### How cost is estimated

The runner embeds [OpenAI pricing](pricing/openai.json) from the Distlang metrics service. Snapshot `openai-12965c3376e6` lists Terra at $1 / $0.05 / $5 and Astra at $8 / $0.40 / $40 per million uncached input, cached input and output tokens, respectively. The calculator prints the snapshot version and keeps the provider-reported amount separate from the estimate.

```text
estimated USD = (max(input - cached, 0) × input rate
                 + cached × cached rate
                 + (output + reasoning) × output rate) / 1,000,000
```

These are list-price estimates. Actual charges depend on the provider and account terms. See [pricing overrides](ARCHITECTURE.md#what-to-record) for custom rates.

## The idea

Keep a capable teacher model in production while a smaller student learns from reviewed examples of the teacher's work. Use Distlang Agent Debugger to record how each task was approached, then measure whether the student can solve new problems in the same codebase with less exploration and lower cost.

The first experiment will use GLM-5.4 as the proposed teacher and a smaller open-weight coding model that supports tool calls and LoRA. We'll select the student after checking its license, training costs, and compatibility with the agent harness.

```text
Production tasks ──► OpenCode ──► Teacher
                                    │
                             Agent Debugger
                                    │
                         Consent and review
                                    │
                       Verified demonstrations
                                    │
                             SFT with LoRA
                                    │
                              Local adapter
                                    │
Unseen tasks ──► Same harness ──► Teacher / Base student / Adapted student
                                    │
                          Independent tests
                                    │
                       Quality and cost comparison
```

OpenCode connects directly to the selected inference endpoint. Distlang records executions and helps select a model. The POC needs no inference proxy, production model registry, or hosted adapter storage. Base weights come from a pinned Hugging Face revision. Training can run on rented GPUs, with adapters saved locally.

## 1. Establish the benchmark first

Start with one repository whose build and tests run in isolation. A candidate is Distlang's metrics service. Use realistic bug fixes, API changes, refactors, and feature requests that exercise shared conventions but require different solutions.

Each task needs a pinned starting commit, a user request, a reproducible environment, hidden acceptance tests, regression checks, and fixed time, tool-call, and token budgets. Check that the starting state fails the relevant acceptance test and a reference solution passes it. Keep solutions, future commits, and hidden tests outside the agent's workspace.

Proposed initial split:

| Split | Distinct tasks | Purpose |
| --- | ---: | --- |
| Training | 60 | Generate teacher demonstrations |
| Validation | 15 | Compare checkpoints and select settings |
| Held-out test | 25 | Evaluate the frozen approach once |

Split by task family before collecting runs. Keep related fixes, near-duplicates, and all attempts at the same task together. Exclude training sessions that reveal validation or test solutions. Include a separate set of unrelated coding tasks to check for regressions.

Run each attempt in a fresh sandbox with the same starting files, instructions, permissions, tools, and budgets. Record model-specific chat templates, sampling settings, and seeds where supported. Repeat each task three times initially. Repeats measure variability; they do not create new independent tasks.

## 2. Turn teacher runs into training examples

Three attempts on 60 training tasks produce **180 candidate trajectories** before filtering. A trajectory is the sequence of instructions, assistant actions, tool calls, tool results, and final response for one attempt.

First audit whether Agent Debugger captures enough information to reconstruct the sequence faithfully. Require explicit training consent, remove secrets and sensitive content, and review examples before training. Keep sessions, private fixtures, datasets, and adapters out of this public repository.

### How the Agent Debugger score enters SFT

Use **filtered supervised fine-tuning (SFT)** first. The overall score helps select demonstrations. The training targets are the teacher's assistant actions and responses.

1. Reject attempts that fail acceptance or regression checks, even if the session score is high.
2. Rank passing attempts for the same task using the assessment and supporting evidence. Review tool precision, verification, context use, and unnecessary retries. The overall score also reflects user prompting, so avoid using it as a universal cutoff.
3. Select the best reviewed trajectory per task initially. Retain alternative solutions for a later experiment. Record the evaluator version and any fallback assessment.
4. Format examples using the student's chat template. Compute loss on desired assistant responses and tool calls, with prompts and tool results supplied as context. Exclude failed detours from the learning targets while preserving the context needed to interpret subsequent actions.

For example, if the highest-scoring run fails a hidden test, discard it. If two runs pass, prefer the one that verifies its change with fewer unnecessary steps. Compare this selection method with randomly selected passing runs to test whether the score adds value.

Weighted SFT and preference optimization are follow-up experiments. Keep the first experiment simple enough to isolate the effect of demonstration quality.

## 3. Measure the learning curve

Establish baselines before training: the teacher, the unmodified student, and the student with improved repository instructions. Compare each adapter against the same base model under identical evaluation conditions.

Train separate LoRA adapters from the same pinned base using nested sets of **10, 25, and 50** verified trajectories, as data permits. Expand to 100, 250, 500, and 1,000 only after collecting enough additional examples. Track distinct tasks alongside trajectory counts so repeated solutions are visible.

For each run, record the dataset snapshot, base revision, adapter SHA-256, training settings, training cost, and harness version. Distinguish configured model identity from evidence of what the endpoint actually loaded.

Plot validation performance against training set size. Freeze the selected adapter and switching policy before opening the held-out test set.

| Question | Measurement |
| --- | --- |
| Can the student solve new problems? | Fraction of attempts passing acceptance and regression checks, averaged across tasks |
| Is it reliable? | Per-task variation across attempts and fraction of tasks passing all attempts |
| Does it navigate the repository better? | Searches, file reads, failed commands, and tool calls before completion |
| Does it need less context? | Total input, uncached input, and output tokens per successful task |
| Does caching improve? | Prefix-cache hits and queries under controlled cold and warm runs, where available |
| Is it faster and cheaper? | End-to-end latency and total inference cost per successful task |
| Does it retain general ability? | Performance on unrelated coding tasks |

Report uncertainty using paired comparisons across tasks. The initial 25-task test set is a pilot; expand it before making strong claims about small differences. A higher cache hit rate is a separate hypothesis. Shorter prompts can reduce computation even when cache hit rates fall.

## 4. Test model switching and economics

Start with explicit model selection per run. Keep the teacher as the production default while the student runs in isolation. Once a task category performs well on validation, test a student-first policy with teacher fallback on failed verification or budget exhaustion.

Use checks available in production to trigger fallback. Reserve hidden benchmark tests for independent scoring. Evaluate the student alone and the combined policy separately so teacher rescues cannot hide student failures.

```text
Cost per success = total inference spend on all attempts / successful tasks
Break-even tasks = one-time optimization cost / savings per comparable task
```

Include failed attempts and teacher retries in spend. Account separately for incremental teacher data generation, review, training, evaluation, and idle GPU costs. Break-even requires positive savings.

**Proposed decision criteria**

- Student alone: reach at least 90% of the teacher's success rate on unseen repository tasks. If the teacher solves 80%, the student target is 72%.
- Switching policy: reduce cost per successful task by at least 20% versus teacher-only execution while preserving correctness within a tolerance defined before testing.
- Show a benefit over improved repository instructions and check for regressions on unrelated tasks. If results are inconclusive, collect more independent tasks before switching production traffic.

## Roadmap

- [ ] **0.1 Benchmark:** Build isolated task fixtures and independent verification.
- [ ] **0.2 Baselines:** Measure the teacher and untrained student with standard and improved instructions.
- [ ] **0.3 Data collection:** Audit capture fidelity and select consented, verified demonstrations.
- [ ] **0.4 Training:** Train and load a local LoRA adapter.
- [ ] **0.5 Learning curve:** Compare checkpoints, context use, reliability, and cost.
- [ ] **0.6 Model switching:** Test student-first execution with teacher fallback.
- [ ] **0.7 Decision:** Publish aggregate findings and decide whether production infrastructure is justified.

## Related research

[SERA: Soft-Verified Efficient Repository Agents](https://arxiv.org/abs/2601.20789) studies repository specialization using synthetic coding trajectories and SFT. Its repository-specific experiments used 8,000 trajectories per repository. This POC asks how much can be learned from a smaller collection of reviewed agent executions using LoRA. The required data volume and achievable gains remain open questions.
