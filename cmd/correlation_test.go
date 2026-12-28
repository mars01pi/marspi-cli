package cmd

import (
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
)

func TestInterleavedAgentOutputAndToolCompletion(t *testing.T) {
	model := newReplModel(t.Context(), nil, "test")
	var stream events.Stream
	stream.Subscribe(func(event events.Event) {
		ui.RenderAgentEvent(func(output ui.Event) {
			if output.AgentID != event.AgentID || output.NodeID != "node" || output.RunID != "graph" || output.TurnID == "" || output.ToolCallID != event.ToolCallID {
				t.Errorf("missing correlation: %+v", output)
			}
			model.renderEvent(output)
		}, event)
	})
	stream.Start()
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Iteration: 1, Type: agent.EventMessageDelta, DeltaField: agent.DeltaContent, Delta: worker})
	}
	if len(model.live) != 2 {
		t.Fatalf("live streams=%d", len(model.live))
	}
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Iteration: 1, Type: agent.EventMessageEnd, Streamed: true})
	}
	if len(model.live) != 0 {
		t.Fatal("stream did not finish")
	}
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Type: agent.EventToolStart, ToolCallID: "same", ToolName: "read"})
	}
	first := len(model.histItems) - 2
	for _, worker := range []string{"alpha", "beta"} {
		stream.Accept(t.Context(), agent.Event{RunID: "graph", NodeID: "node", AgentID: worker, Type: agent.EventToolEnd, ToolCallID: "same", ToolName: "read", ToolOK: worker == "alpha"})
	}
	if len(model.histItems) != first+2 || model.histItems[first].style != "tool-ok" || !strings.Contains(model.histItems[first].text, "alpha") || model.histItems[first+1].style != "tool-fail" {
		t.Fatalf("tool results attached to wrong row: %+v", model.histItems)
	}
}

func TestBlockingFallbackDiscardsPartialStream(t *testing.T) {
	model := newReplModel(t.Context(), nil, "test")
	event := events.Event{MessageID: "one"}
	event.Type = agent.EventMessageDelta
	event.DeltaField = agent.DeltaContent
	event.Delta = "partial"
	ui.RenderAgentEvent(model.renderEvent, event)
	event.Type = agent.EventMessageEnd
	event.Content = "replacement"
	ui.RenderAgentEvent(model.renderEvent, event)
	if len(model.live) != 0 || len(model.histItems) != 2 || model.histItems[1].text != "replacement" {
		t.Fatalf("live=%v history=%v", model.live, model.histItems)
	}
}
