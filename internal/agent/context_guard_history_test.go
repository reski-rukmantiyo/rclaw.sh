package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/config"
	"github.com/nextlevelbuilder/goclaw/internal/providers"
)

func TestContextGuard_HistoryWindow(t *testing.T) {
	history := make([]providers.Message, 12)
	for i := range history {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		history[i] = providers.Message{Role: role, Content: fmt.Sprintf("msg-%02d", i)}
	}

	for _, tc := range []struct {
		name      string
		maxTurns  int
		wantFirst int
	}{
		{"unset uses default 5", 0, 7},
		{"configured 10", 10, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.ContextGuardConfig{Enabled: true, MaxHistoryTurns: tc.maxTurns}
			g := &ContextGuard{config: cfg}
			payload := g.buildRequest("hi", history, "Hana").Messages[1].Content

			for i := range history {
				label := fmt.Sprintf("msg-%02d", i)
				if want := i >= tc.wantFirst; strings.Contains(payload, label) != want {
					t.Errorf("%s in payload = %v, want %v", label, !want, want)
				}
			}
			if got, want := effectiveGuardMaxHistory(cfg), len(history)-tc.wantFirst; got != want {
				t.Errorf("effectiveGuardMaxHistory = %d, want %d (value written to the trace)", got, want)
			}
		})
	}
}

func TestContextGuard_HistorySkipsToolTraffic(t *testing.T) {
	history := []providers.Message{
		{Role: "user", Content: "nama saya King"},
		{Role: "assistant", Content: "Ayah atau Bunda?"},
		{Role: "user", Content: "cek jadwal poli gigi"},
		{Role: "assistant", ToolCalls: []providers.ToolCall{{ID: "t1", Name: "use_skill"}}},
		{Role: "tool", ToolCallID: "t1", Content: "SKILL-DUMP-1"},
		{Role: "assistant", ToolCalls: []providers.ToolCall{{ID: "t2", Name: "read_file"}}},
		{Role: "tool", ToolCallID: "t2", Content: "SKILL-DUMP-2"},
		{Role: "assistant", Content: "Poli Gigi buka Rabu 16.00"},
		{Role: "user", Content: "ok"},
		{Role: "assistant", Content: "Siap"},
	}
	g := &ContextGuard{config: &config.ContextGuardConfig{Enabled: true}}
	payload := g.buildRequest("daftar", history, "Hana").Messages[1].Content

	for _, want := range []string{"Ayah atau Bunda?", "cek jadwal poli gigi", "Poli Gigi buka Rabu 16.00", "user: ok", "assistant: Siap"} {
		if !strings.Contains(payload, want) {
			t.Errorf("payload missing conversation message %q", want)
		}
	}
	for _, unwanted := range []string{"SKILL-DUMP", "tool:", "nama saya King"} {
		if strings.Contains(payload, unwanted) {
			t.Errorf("payload contains %q, want only the last 5 conversation messages", unwanted)
		}
	}
}
