# Software Requirements Specification: Pool-Backed MCP Server Stays "Disconnected" After One Tool Timeout

**Project**: GoClaw Gateway
**Release**: 2026.3.0
**Version**: 0.1-draft
**Date**: 2026-12-14
**Status**: Implemented (code-complete, unit test with a real MCP server passes under `-race`). Live verification on the running gateway is pending.
**Difficulty**: Low
**Estimate**: 0.5 days

---

## Revision History

| Version | Date | Changes |
|---------|------|---------|
| 0.1-draft | 2026-12-14 | Root cause found from `spans` and `mcp_health_checks` data. Fix implemented in `internal/mcp`. |

---

## 1. Summary

Scheduled agent runs (cron and heartbeat) often report "Falcon MCP (`mcp-cs`) is disconnected", while a manual retry a few minutes later works. One slow tool call is the trigger. When it hits the tool timeout, the gateway closes the shared pool connection. Pool-backed tools have no on-demand reconnect, so every later call in the same run fails at once with `MCP server "mcp-cs" is disconnected`. The connection comes back only when the pool health loop counts 3 failed pings and reconnects, about 40 to 90 seconds later. This SRS owns the gateway side of that failure.

## 2. Scope

**In scope**:

- On-demand reconnect for BridgeTools backed by the shared MCP pool (`Pool.Acquire` path).
- Serialized reconnect, so concurrent callers and the health loop never replace a client twice.
- Removal of the duplicate non-atomic `serverState.client` field. All access goes through `clientPtr`.
- Per-server health settings applied before the pool health loop starts. This removes a data race that the new test exposed.

**Out of scope**:

- Why `falcon_search_detections` takes more than 60 s. That is the upstream Falcon API or the `mcp-cs` stdio server.
- Whether a single tool timeout should close the connection at all. The current behavior also aborts other in-flight calls on the same server.
- Per-user pool tools (`internal/agent/loop_mcp_user.go`). They pass no `markDisconnected`, so a timeout does not close them.

## 3. Root Cause Analysis

### 3.1 Evidence

`mcp-cs` is a `stdio` server with `require_user_credentials: false`, so it uses the shared pool path (`Manager.connectViaPool`).

Tool spans for 2026-12-14 (`spans` joined to `traces`):

| Time (UTC) | Run | Result | Duration |
|------------|-----|--------|----------|
| 10:00:47 | cron | `MCP tool "mcp_mcp_cs__falcon_search_detections" timeout after 60s` (2 parallel calls) | 63.8 s |
| 10:01:53 | cron | `MCP server "mcp-cs" is disconnected` | 0 ms |
| 10:01:55 | cron | `MCP server "mcp-cs" is disconnected` | 0 ms |

`mcp_health_checks` for `mcp-cs`: `unhealthy` (transport closed) at 10:01:47, 10:01:48 and 10:01:54, `reconnecting` at 10:01:54, `healthy` at 10:02:24.

Every "disconnected" burst since 2026-12-07 follows a timeout. Cron runs see it most because they send the most parallel, wide Falcon queries. One manual WhatsApp run on 2026-12-07 hit it too.

### 3.2 Mechanism

1. `BridgeTool.Execute` (`internal/mcp/bridge_tool.go`) hits `DeadlineExceeded` and calls `markDisconnected`.
2. For pool tools, `markDisconnected` sets `connected=false` and closes the client. No reconnect is scheduled.
3. Pool tools were built with `reconnectFunc=nil`. The next `Execute` sees `connected=false` and returns `MCP server %q is disconnected` without trying.
4. The pool health loop pings the closed client. After `healthFailThreshold` (default 3) failures it calls `reconnectWithBackoff`.
5. The agent run has already ended with the error. A human retry lands after step 4, so it works.

Manager-owned (non-pool) tools did not have this bug. Their `markDisconnected` starts a reconnect, and their `reconnectFunc` reconnects on the next call.

## 4. Functional Requirements

### FR-00: A pool-backed tool call after a timeout reconnects

When a pool-backed MCP server is marked disconnected, the next tool call must reconnect synchronously and run, instead of failing at once.

Acceptance criteria:

- [x] `TestPoolBridgeTool_CallAfterTimeoutReconnects`: a call that times out, then a call to another tool on the same server, returns the tool result.
- [x] Concurrent reconnect attempts (several tool calls, plus the health loop) run `fullReconnect` once. The others see `connected=true` and reuse the new client.
- [ ] Live: a cron run where a Falcon call times out continues with its next `mcp-cs` call, and no `is disconnected` span follows.

### FR-01: One race-safe client reference

`serverState` keeps only `clientPtr`. Health loops, eviction and reconnects all read it with `Load()`.

Acceptance criteria:

- [x] `go test -race ./internal/mcp/` passes.

### FR-02: Health settings applied before the health loop starts

`Pool.Acquire` takes the parsed health settings and applies them to a new entry before `poolHealthLoop` starts. A reused entry keeps its settings. Server updates already evict the pool entry (`internal/http/mcp.go`), so new settings apply on the next connection.

Acceptance criteria:

- [x] No data race between `connectViaPool` and `poolHealthLoop` under `-race`.

## 5. System Impact

- `internal/mcp/manager.go`: `serverState.client` removed, `reconnMu` added, `applyHealthSettings` added.
- `internal/mcp/manager_connect.go`: pool BridgeTools get a `reconnect` func. `fullReconnect` takes `reconnMu` and returns early when already connected. All pings use `clientPtr.Load()`.
- `internal/mcp/pool.go`: `Acquire` takes `healthSettings`. All client access uses `clientPtr.Load()`.
- `internal/mcp/manager_tools.go`: close uses `clientPtr.Load()`.
- No schema, API, i18n or UI change.

## 6. Test Plan

- Unit: `go test -race ./internal/mcp/ -run TestPoolBridgeTool_CallAfterTimeoutReconnects`. It uses a real streamable-HTTP MCP server (`mcp-go` `NewTestStreamableHTTPServer`). It fails on the old code with `MCP server "svc" is disconnected`.
- Live: restart the gateway with the new binary. Watch `spans` for `mcp_mcp_cs%` after the next timeout.

## 7. Risks and Open Questions

- A stdio reconnect starts a new `mcp-cs` process. It can take a few seconds. The reconnect is bounded by the server's `timeout_sec`.
- Closing the connection on one timeout also aborts other in-flight calls on that server. The two 10:00:47 timeouts ended in the same millisecond. Keeping the connection open on timeout is a separate decision.
- The Falcon queries that time out are wide (`limit: 100`, multi-hour windows). Narrower prompts or a larger `timeout_sec` for `mcp-cs` would cut the trigger.

## 8. Implementation Plan

1. Failing test on the real pool path (done).
2. Remove `serverState.client`, use `clientPtr` everywhere (done).
3. Add `reconnMu` and early return in `fullReconnect`. Add pool `reconnect` func (done).
4. Pass health settings into `Pool.Acquire` (done).
5. Live verification on the running gateway (pending).

## 9. Proposed Error Codes

None. The existing tool error strings stay. `MCP server %q reconnect failed: %v` is now reachable for pool tools when the reconnect itself fails.
