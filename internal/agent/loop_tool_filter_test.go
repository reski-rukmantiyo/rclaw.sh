package agent

import (
	"strings"
	"testing"

	"github.com/nextlevelbuilder/goclaw/internal/providers"
)

// The pipeline numbers iterations from 0 (pipeline.go: for Iteration = 0; Iteration < MaxIterations),
// so with MaxIterations = 10 the last LLM call runs at iteration 9. That call must get no tools
// and the "Final iteration reached" hint; otherwise the model may call a tool, the loop ends,
// and the user receives "..." (SRS 020).
func TestBuildFilteredTools_LastPipelineIterationForcesTextAnswer(t *testing.T) {
	const maxIter = 10
	l := buildImageGenLoop(true, &imageCapableProvider{imageGen: true})

	defs, _, msgs := l.buildFilteredTools(&RunRequest{}, false, maxIter-1, maxIter, nil)

	if len(defs) != 0 {
		t.Errorf("last iteration (%d of 0..%d) must offer no tools; got %d", maxIter-1, maxIter-1, len(defs))
	}
	if !hasFinalIterationHint(msgs) {
		t.Errorf("last iteration must append the final-iteration hint; got %d messages", len(msgs))
	}
}

func TestBuildFilteredTools_EarlierIterationKeepsTools(t *testing.T) {
	const maxIter = 10
	l := buildImageGenLoop(true, &imageCapableProvider{imageGen: true})

	defs, _, msgs := l.buildFilteredTools(&RunRequest{}, false, maxIter-2, maxIter, nil)

	if len(defs) == 0 {
		t.Error("iteration before the last must keep tools")
	}
	if hasFinalIterationHint(msgs) {
		t.Error("iteration before the last must not get the final-iteration hint")
	}
}

func hasFinalIterationHint(msgs []providers.Message) bool {
	for _, m := range msgs {
		if m.Role == "user" && strings.Contains(m.Content, "Final iteration reached") {
			return true
		}
	}
	return false
}
