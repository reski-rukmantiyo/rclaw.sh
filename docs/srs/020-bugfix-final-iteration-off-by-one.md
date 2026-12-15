# Software Requirements Specification: Agent Replies "..." When a Run Reaches Its Iteration Limit

**Project**: GoClaw Gateway
**Release**: 2026.3.0
**Version**: 0.1-draft
**Date**: 2026-12-15
**Status**: Implemented (code-complete, unit repro passes). Live verification on the running gateway is pending.
**Difficulty**: Low
**Estimate**: 0.5 days

---

## Revision History

| Version | Date | Changes |
|---------|------|---------|
| 0.1-draft | 2026-12-15 | Root cause found from Felix traces and spans. Fix implemented in `internal/agent/loop_tool_filter.go`. |

---

## 1. Summary

Agent `felix` often answered `...` instead of a report. Every affected run used exactly `max_tool_iterations` (10) LLM calls. The last LLM call still had tools, so the model asked for another tool call. The tools ran, the loop ended, and no text answer existed. The finalize stage then delivered the `...` fallback. The check that should remove tools on the last iteration never ran because of an off-by-one error: it compared a 0-based iteration counter with the iteration limit.

## 2. Scope

**In scope**:

- The final-iteration check in `buildFilteredTools`, so the last LLM call of a run gets no tools and the "Final iteration reached" hint.
- Regression tests that use the iteration numbers the pipeline actually passes.

**Out of scope**:

- Felix's `max_tool_iterations` value (10, default is 30). Raising it is an operator choice in the agent settings.
- Felix's model making only one tool call per step (see the parallel tool calls note from 2026-12-08). This makes long scheduled checks reach the limit more often, but it is a separate topic.
- The `...` fallback itself in `internal/pipeline/finalize_stage.go`. Channels need non-empty content, so the fallback stays.
- The 70% and 90% budget nudges in `ThinkStage.maybeInjectNudge`. They use the same 0-based counter and fire one step later than their percentages suggest, which is acceptable.

## 3. Root Cause Analysis

### 3.1 Evidence

Felix root traces, 2026-12-14 11:00 to 2026-12-15 05:30 UTC: 7 runs ended with `output_preview = '...'` (05:21, 03:06, 21:17, 20:13, 19:11, 15:54, 12:41). All 7 had `llm_call_count = 10`. Runs with a real answer had 2 to 10 LLM calls; a run with 10 calls only succeeded when the model chose to answer on its own at the last call.

Spans of the 05:21 run (newest first):

```
05:28:40  tool_call  mcp_mcp_cs__falcon_search_recon_rules
05:28:40  tool_call  mcp_mcp_cs__falcon_search_recon_notifications
05:26:30  llm_call   ...Qwen4-35B-A3B... #10   finish_reason=tool_calls
```

The last LLM call ended with `tool_calls`, so there was no text after it.

### 3.2 Mechanism

1. `Pipeline.Run` (`internal/pipeline/pipeline.go`) loops `for state.Iteration = 0; state.Iteration < MaxIterations`. Iterations are 0-based: with a limit of 10 they are 0 to 9.
2. `makeBuildFilteredTools` (`internal/agent/loop_pipeline_callbacks.go`) passes `state.Iteration` and the limit to `buildFilteredTools`.
3. `buildFilteredTools` (`internal/agent/loop_tool_filter.go`) removed tools and added the final hint only when `iteration == maxIter`. That value is never reached, so the last call always had tools.
4. When the model called a tool at the last iteration, the loop ended after running it. `FinalContent` was empty, and `FinalizeStage` set it to `...`.

The check came from the v2 loop, which counted iterations from 1. The v3 pipeline (`8f56ddaa`) counts from 0 and did not update it. `TestImageGenGate_FinalIteration_AllToolsStripped` called `buildFilteredTools` with `(5, 5)`, a value the pipeline never sends, so it passed.

## 4. Functional Requirements

### FR-00: The last iteration forces a text answer

On the last iteration of a run (`iteration == maxIter-1`), the LLM call must get no tools and the `[System] Final iteration reached...` hint.

Acceptance criteria:

- [x] `TestBuildFilteredTools_LastPipelineIterationForcesTextAnswer`: with `maxIter = 10`, iteration 9 returns no tools and appends the hint. It fails on the old code with `last iteration (9 of 0..9) must offer no tools; got 1`.
- [x] `TestBuildFilteredTools_EarlierIterationKeepsTools`: iteration 8 keeps tools and gets no hint.
- [x] `TestImageGenGate_FinalIteration_AllToolsStripped` uses `(4, 5)`.
- [ ] Live: a Felix scheduled security check that uses all 10 iterations ends with a text report, not `...`.

## 5. System Impact

- `internal/agent/loop_tool_filter.go`: condition changed from `iteration == maxIter` to `iteration >= maxIter-1`.
- `internal/agent/loop_tool_filter_test.go`: new regression tests.
- `internal/agent/image_gen_gate_test.go`: final-iteration test uses a pipeline-realistic iteration.
- Runs now have one fewer iteration with tools: with a limit of 10, at most 9 LLM calls can call tools. The tenth call always answers in text.
- No schema, API, i18n or UI change. Desktop (SQLite) build compiles unchanged.

## 6. Test Plan

- Unit: `go test ./internal/agent/ ./internal/pipeline/`.
- Build: `go build ./...` and `go build -tags sqliteonly ./...`.
- Live: restart the gateway with the new binary. Watch Felix's next scheduled checks. Query root traces with `llm_call_count = 10` and confirm `output_preview` is not `...`.

## 7. Risks and Open Questions

| Risk or question | Draft decision |
|------------------|----------------|
| Long tasks lose one tool step. | Accept. A text answer is worth more than a tenth tool call whose result nobody sees. Raise `max_tool_iterations` for agents that need more steps. |
| Felix's limit of 10 is low for its scheduled checks (10 to 21 tool calls). | Operator decision. Suggest raising it to 20 or the default 30. |
| A request with `MaxIterations = 1` now gets no tools. | Accept. With one call, a tool call could never be followed by an answer. No caller sets a value this small today. |

## 8. Implementation Plan

1. Failing regression test (done).
2. Fix the final-iteration condition (done).
3. Live verification on the running gateway (pending).

## 9. Proposed Error Codes

None.
