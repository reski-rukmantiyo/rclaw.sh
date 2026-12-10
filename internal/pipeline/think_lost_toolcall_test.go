package pipeline

import (
	"context"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/providers"
)

// A tool_calls finish that carries no tool calls and no text must be retried,
// not delivered as an empty answer ("...").
func TestPipeline_LostToolCallIsRetried(t *testing.T) {
	t.Parallel()
	calls := 0
	deps := &PipelineDeps{
		Config: PipelineConfig{MaxIterations: 5, MaxTokens: 100},
		CallLLM: func(_ context.Context, _ *RunState, _ providers.ChatRequest) (*providers.ChatResponse, error) {
			calls++
			if calls == 1 {
				return &providers.ChatResponse{FinishReason: "tool_calls", Thinking: "update SENDER.md"}, nil
			}
			return &providers.ChatResponse{Content: "Siap, Ayah King!", FinishReason: "stop"}, nil
		},
	}
	p := NewPipeline(nil, []Stage{NewThinkStage(deps), NewToolStage(deps), NewObserveStage(deps)}, nil, *deps)
	state := defaultState()

	if _, err := p.Run(context.Background(), state); err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if calls != 2 {
		t.Errorf("LLM calls = %d, want 2 (one retry)", calls)
	}
	if state.Observe.FinalContent != "Siap, Ayah King!" {
		t.Errorf("FinalContent = %q, want the retried answer", state.Observe.FinalContent)
	}
}

// Retries stop after maxTruncRetries so a server that keeps dropping calls cannot loop forever.
func TestPipeline_LostToolCallRetriesAreBounded(t *testing.T) {
	t.Parallel()
	calls := 0
	deps := &PipelineDeps{
		Config: PipelineConfig{MaxIterations: 10, MaxTokens: 100},
		CallLLM: func(_ context.Context, _ *RunState, _ providers.ChatRequest) (*providers.ChatResponse, error) {
			calls++
			return &providers.ChatResponse{FinishReason: "tool_calls"}, nil
		},
	}
	p := NewPipeline(nil, []Stage{NewThinkStage(deps), NewToolStage(deps), NewObserveStage(deps)}, nil, *deps)
	state := defaultState()

	if _, err := p.Run(context.Background(), state); err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if calls != maxTruncRetries {
		t.Errorf("LLM calls = %d, want %d", calls, maxTruncRetries)
	}
	if state.ExitCode != AbortRun {
		t.Errorf("ExitCode = %v, want AbortRun", state.ExitCode)
	}
}
