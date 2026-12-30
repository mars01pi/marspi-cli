package cmd

import (
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
)

func TestInterleavedAgentOutputAndToolCompletion(t *testing.T) {
	model := tui.New(t.Context(), nil, tui.Workspace{})
	var stream events.Stream
	stream.Subscribe(func(event events.Event) {
		ui.RenderAgentEvent(func(output ui.Event) {
			if output.AgentID != event.AgentID || output.NodeID != "node" || output.RunID != "graph" || output.TurnID == "" || output.ToolCallID != event.ToolCallID {
				t.Errorf("missing correlation: %+v", output)
			}
			model.RenderEvent(output)
		}, event)
	})
	stream.Start()
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Iteration: 1, Type: agent.EventMessageDelta, DeltaField: agent.DeltaContent, Delta: worker})
	}
	if model.LiveStreamCount() != 2 {
		t.Fatalf("live streams=%d", model.LiveStreamCount())
	}
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Iteration: 1, Type: agent.EventMessageEnd, Streamed: true})
	}
	if model.LiveStreamCount() != 0 {
		t.Fatal("stream did not finish")
	}
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Type: agent.EventToolStart, ToolCallID: "same", ToolName: "read"})
	}
	first := len(model.HistorySnapshot()) - 2
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Type: agent.EventToolEnd, ToolCallID: "same", ToolName: "read", ToolOK: worker == "alpha"})
	}
	if len(model.HistorySnapshot()) != first+2 || model.HistorySnapshot()[first].Style != "tool-ok" || !strings.Contains(model.HistorySnapshot()[first].Text, "alpha") || model.HistorySnapshot()[first+1].Style != "tool-fail" {
		t.Fatalf("tool results attached to wrong row: %+v", model.HistorySnapshot())
	}
}

func TestBlockingFallbackDiscardsPartialStream(t *testing.T) {
	model := tui.New(t.Context(), nil, tui.Workspace{})
	event := events.Event{MessageID: "one"}
	event.Type = agent.EventMessageDelta
	event.DeltaField = agent.DeltaContent
	event.Delta = "partial"
	ui.RenderAgentEvent(model.RenderEvent, event)
	event.Type = agent.EventMessageEnd
	event.Content = "replacement"
	ui.RenderAgentEvent(model.RenderEvent, event)
	if model.LiveStreamCount() != 0 || len(model.HistorySnapshot()) != 2 || model.HistorySnapshot()[1].Text != "replacement" {
		t.Fatalf("live=%d history=%v", model.LiveStreamCount(), model.HistorySnapshot())
	}
}
