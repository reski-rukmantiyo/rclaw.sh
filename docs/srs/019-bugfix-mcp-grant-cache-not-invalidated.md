# Software Requirements Specification: New MCP Grants Return "grant revoked" Until Gateway Restart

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
| 0.1-draft | 2026-12-15 | Root cause found from gateway logs and DB state. Fix implemented in `internal/mcp`, `internal/bus` and `cmd`. |

---

## 1. Summary

An admin granted `mcp-cve-server` to agent `felix`. Felix saw the new tools (`mcp_mcp_cve_server__get_cve`, `__source_health`, `__newest_cves`) but every call failed with `MCP tool "...": grant revoked`. The grant row was present and enabled in `mcp_agent_grants`. The runtime grant checker kept a cache from before the grant existed. It never cleared that cache because its event-bus handler had been overwritten by another component that used the same subscriber ID. The same fault meant a revoked grant stayed usable until restart. A second ID collision on `cache:agent` stopped HTTP agent edits from refreshing the agent loop cache.

## 2. Scope

**In scope**:

- Grant checker cache invalidation on MCP grant and server changes.
- Agent router invalidation on `CacheKindAgent` events from the HTTP API.
- A log signal when any `MessageBus` subscriber ID is registered twice.

**Out of scope**:

- `mcp-cve-server` configuration. Its `args` split `Authorization:Bearer` and the token into two arguments, so `mcp-remote` sends no token. The token is also stored in plain `args` instead of encrypted `headers`/`env`. This is an operator fix in the MCP server form.
- Changing `MessageBus.Subscribe` replace-on-duplicate semantics. `TestSubscribe_OverwritesPrevious` pins it as a contract.
- `eventbus` (DomainEventBus) subscriptions. That bus keys handlers by event type and supports many handlers per type.

## 3. Root Cause Analysis

### 3.1 Evidence

DB state on 2026-12-15:

- `mcp_servers`: `mcp-cve-server` (`01a276c7-...`), `enabled = true`.
- `mcp_agent_grants`: row for `felix` (`019d6771-...`), `enabled = true`, no `tool_allow`, created 2026-12-14 22:58 UTC.
- `mcp_user_grants`: empty, so the `LEFT JOIN` in `ListAccessible` does not filter.

Gateway log (WIB), process started 2026-12-14 23:59 WIB, which is before the grant (2026-12-15 05:58 WIB):

```
level=INFO msg="tool call" agent=felix tool=mcp_mcp_cve_server__newest_cves
level=WARN msg=security.mcp_grant_revoked_at_execute agent=019d6771-... user=group:whatsapp-reski:120363407532255610@g.us server=01a276c7-... tool=newest_cves reason=server_not_accessible
```

`reason=server_not_accessible` means the cached entry for that agent and user had no entry for the server. A DB load error would log `mcp.grant_checker.load_failed` instead.

### 3.2 Mechanism

1. `MessageBus.Subscribe(id, handler)` (`internal/bus/bus.go`) stores `subscribers[id] = handler`. A second call with the same ID silently replaces the first handler.
2. `cmd/gateway_managed.go` `wireExtras` creates the grant checker first. `NewStoreGrantChecker` (`internal/mcp/grant_checker.go`) subscribes as `bus.TopicCacheMCP` to clear its cache.
3. Later in `wireExtras`, the agent router subscribes as `bus.TopicCacheMCP` too. The grant checker handler is gone.
4. Granting the server (`internal/http/mcp_grants.go`) broadcasts `CacheKindMCP`. Only the router handler runs. The agent loop reloads and registers the new BridgeTools.
5. The grant checker cache (keyed by agent and user, no TTL) still holds the entry built before the grant. `BridgeTool.Execute` (`internal/mcp/bridge_tool.go`) rechecks the grant, finds no server, and returns `grant revoked`.

Same pattern, second instance: `wireExtras` subscribes the agent router as `bus.TopicCacheAgent`. `wireChannelEventSubscribers` (`cmd/gateway_channels_setup.go`), called later from `cmd/gateway.go`, subscribes the channel group-agent cache refresh with the same ID. HTTP agent create, update and delete (`internal/http/agents.go`) only emit `CacheKindAgent`, so the router never drops the stale loop. WS methods are not affected because they call `InvalidateAgent` directly.

A scan of every `msgBus.Subscribe` ID in `cmd/` and `internal/` found only these two duplicates.

## 4. Functional Requirements

### FR-00: Grant changes take effect without a restart

After an MCP grant is created, changed or revoked, the next tool call must use the new grant state.

Acceptance criteria:

- [x] `TestStoreGrantChecker_BusInvalidateSurvivesOtherMCPSubscribers`: with another `bus.TopicCacheMCP` subscriber present, a grant added after the cache was filled is allowed after the `CacheKindMCP` broadcast. It fails on the old code with `grant created after cache fill is still denied after MCP cache invalidate`.
- [ ] Live: grant an MCP server to an agent that has already run, then call one of its tools without a restart. No `security.mcp_grant_revoked_at_execute` line.
- [ ] Live: revoke the grant, then call the tool. The call returns `grant revoked`.

### FR-01: HTTP agent edits refresh the agent loop

`CacheKindAgent` events with a key must reach `agentRouter.InvalidateAgent`.

Acceptance criteria:

- [x] The channel group-agent refresh subscribes as `bus.TopicCacheAgent + ":channel_group_agents"`, so the router handler is no longer replaced.
- [ ] Live: edit an agent through the HTTP API, then send it a message. The new settings apply without a restart.

### FR-02: Duplicate subscriber IDs are visible

`MessageBus.Subscribe` keeps replace semantics but logs `bus.subscriber_replaced` with the ID when it replaces a handler.

Acceptance criteria:

- [x] `go test ./internal/bus/` passes, including `TestSubscribe_OverwritesPrevious`.
- [ ] Live: gateway startup logs no `bus.subscriber_replaced` line.

## 5. System Impact

- `internal/mcp/grant_checker.go`: subscriber ID `bus.TopicCacheMCP + ":grant_checker"`.
- `cmd/gateway_channels_setup.go`: subscriber ID `bus.TopicCacheAgent + ":channel_group_agents"`.
- `internal/bus/bus.go`: `Subscribe` logs `bus.subscriber_replaced` on a duplicate ID.
- `internal/mcp/grant_checker_test.go`: new regression test.
- No schema, API, i18n or UI change. Desktop (SQLite) build compiles unchanged.

## 6. Test Plan

- Unit: `go test ./internal/mcp/ -run TestStoreGrantChecker` and `go test ./internal/bus/`.
- Build: `go build ./...` and `go build -tags sqliteonly ./...`.
- Live: restart the gateway with the new binary. Check startup logs for `bus.subscriber_replaced`. Run the FR-00 and FR-01 live steps.

## 7. Risks and Open Questions

| Risk or question | Draft decision |
|------------------|----------------|
| Before this fix, revoking an MCP grant did not stop an agent that had already cached access. | Until every gateway runs the fix, treat revocations as effective only after a restart. |
| Could the new warning fire for WS clients? | No. They subscribe with the connection ID, which is unique per connection. |
| Should a test fail when two production wiring sites share an ID? | Not now. It needs the full gateway wiring. The startup warning is the cheaper guard. |

## 8. Implementation Plan

1. Failing regression test for the grant checker (done).
2. Unique subscriber IDs for the grant checker and the channel group-agent refresh (done).
3. Duplicate-ID warning in `MessageBus.Subscribe` (done).
4. Live verification on the running gateway (pending).

## 9. Proposed Error Codes

None. The `grant revoked` tool error stays and is now returned only for a real missing or revoked grant.
