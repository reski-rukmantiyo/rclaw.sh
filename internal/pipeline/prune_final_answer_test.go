package pipeline

import (
	"context"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/providers"
)

// overBudgetDeps builds deps where history never fits the budget, even after compaction.
// budget = 1000 - 0 - 100 = 900; 50 msgs * 100 tokens = 5000.
func overBudgetDeps(resp *providers.ChatResponse, compactCalls *int) *PipelineDeps {
	return &PipelineDeps{
		Config:       PipelineConfig{ContextWindow: 1000, MaxTokens: 100, MaxIterations: 5},
		TokenCounter: &mockTokenCounter{countPerMessage: 100},
		PruneMessages: func(msgs []providers.Message, _ int) ([]providers.Message, PruneStats) {
			return msgs, PruneStats{}
		},
		CompactMessages: func(_ context.Context, msgs []providers.Message, _ string) ([]providers.Message, error) {
			*compactCalls++
			return msgs, nil
		},
		CallLLM: func(_ context.Context, _ *RunState, _ providers.ChatRequest) (*providers.ChatResponse, error) {
			return resp, nil
		},
	}
}

func overBudgetState() *RunState {
	state := defaultState()
	history := make([]providers.Message, 50)
	for i := range history {
		history[i] = providers.Message{Role: "user", Content: "msg"}
	}
	state.Messages.SetHistory(history)
	return state
}

// A final answer must survive an over-budget history: there is no next LLM call to prune for.
func TestPipeline_FinalAnswerSurvivesOverBudgetHistory(t *testing.T) {
	t.Parallel()
	compactCalls := 0
	deps := overBudgetDeps(&providers.ChatResponse{Content: "Halo!", FinishReason: "stop"}, &compactCalls)
	p := NewPipeline(nil, []Stage{
		NewThinkStage(deps),
		NewPruneStage(deps, NewMemoryFlushStage(deps)),
		NewToolStage(deps),
		NewObserveStage(deps),
	}, nil, *deps)
	state := overBudgetState()

	if _, err := p.Run(context.Background(), state); err != nil {
		t.Fatalf("Run() error: %v", err)
	}
	if state.Observe.FinalContent != "Halo!" {
		t.Errorf("FinalContent = %q, want %q", state.Observe.FinalContent, "Halo!")
	}
	if state.ExitCode != BreakLoop {
		t.Errorf("ExitCode = %v, want BreakLoop", state.ExitCode)
	}
	if compactCalls != 0 {
		t.Errorf("CompactMessages called %d times, want 0 after a final answer", compactCalls)
	}
}

// Tool-call iterations still prune and abort when history cannot fit the next call.
func TestPruneStage_ToolCallResponse_StillAbortsOverBudget(t *testing.T) {
	t.Parallel()
	compactCalls := 0
	deps := overBudgetDeps(nil, &compactCalls)
	stage := NewPruneStage(deps, NewMemoryFlushStage(deps))
	state := overBudgetState()
	state.Think.LastResponse = &providers.ChatResponse{
		ToolCalls: []providers.ToolCall{{ID: "t1", Name: "read_file"}},
	}

	if err := stage.Execute(context.Background(), state); err != nil {
		t.Fatalf("Execute() error: %v", err)
	}
	if compactCalls == 0 {
		t.Error("CompactMessages should run before the next LLM call")
	}
	if stage.Result() != AbortRun {
		t.Errorf("Result() = %v, want AbortRun", stage.Result())
	}
}
