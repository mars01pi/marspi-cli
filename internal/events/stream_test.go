package events

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/mars/marspi-core/agent"
)

func TestConcurrentSourcesKeepGraphAndMessageIDs(t *testing.T) {
	var stream Stream
	var received []Event
	stream.Subscribe(func(event Event) { received = append(received, event) })
	stream.Start()
	var group sync.WaitGroup
	for index := range 12 {
		group.Go(func() {
			raw := agent.Event{RunID: "graph", NodeID: fmt.Sprintf("node-%d", index), AgentID: "worker", Iteration: 1}
			raw.Type = agent.EventTurnStart
			stream.Accept(t.Context(), raw)
			raw.Type = agent.EventMessageStart
			stream.Accept(t.Context(), raw)
			raw.Type = agent.EventMessageDelta
			raw.DeltaField = agent.DeltaContent
			raw.Delta = "first"
			stream.Accept(t.Context(), raw)
			raw.DeltaField = agent.DeltaReasoning
			raw.Delta = "more"
			stream.Accept(t.Context(), raw)
			raw.DeltaField = agent.DeltaContent
			raw.Delta = "first part"
			stream.Accept(t.Context(), raw)
			raw.Type = agent.EventMessageEnd
			stream.Accept(t.Context(), raw)
		})
	}
	group.Wait()
	stream.Finish(agent.RunResult{}, nil)
	turns, messages := map[string]string{}, map[string]string{}
	if len(received) != 12*6+2 {
		t.Fatalf("events=%d", len(received))
	}
	for _, event := range received[1 : len(received)-1] {
		if event.RunID != "graph" || event.AgentID != "worker" || event.TurnID == "" || event.TaskID != received[0].TaskID || event.SessionID == "" {
			t.Fatalf("lost correlation: %+v", event)
		}
		if other, found := turns[event.TurnID]; found && other != event.NodeID {
			t.Fatal("turn collision")
		}
		turns[event.TurnID] = event.NodeID
		if event.Type == agent.EventTurnStart {
			continue
		}
		if event.MessageID == "" {
			t.Fatal("missing message ID")
		}
		if other, found := messages[event.MessageID]; found && other != event.NodeID {
			t.Fatal("message collision")
		}
		messages[event.MessageID] = event.NodeID
		if event.Type == agent.EventMessageDelta && event.Delta == "first part" && event.Fragment != " part" {
			t.Fatalf("fragment=%q", event.Fragment)
		}
	}
	if len(turns) != 12 || len(messages) != 12 {
		t.Fatalf("turns=%d messages=%d", len(turns), len(messages))
	}
}

func TestTaskOutcomesAndSubscription(t *testing.T) {
	var stream Stream
	var received []Event
	unsubscribe := stream.Subscribe(func(event Event) { received = append(received, event) })
	for _, scenario := range []struct {
		err    error
		status string
	}{
		{nil, "completed"}, {context.Canceled, "canceled"}, {context.DeadlineExceeded, "timeout"}, {errors.New("save failed"), "failed"},
	} {
		stream.Start()
		stream.Finish(agent.RunResult{Content: "result"}, scenario.err)
		first, last := received[len(received)-2], received[len(received)-1]
		if first.Type != TaskStart || last.Type != TaskEnd || first.TaskID == "" || first.TaskID != last.TaskID || last.Status != scenario.status || last.Result.Content != "result" {
			t.Fatalf("start=%+v end=%+v", first, last)
		}
		if len(received) > 2 && (first.TaskID == received[0].TaskID || first.SessionID != received[0].SessionID) {
			t.Fatal("session or task scope changed")
		}
	}
	unsubscribe()
	stream.Start()
	stream.Finish(agent.RunResult{}, nil)
	if len(received) != 8 {
		t.Fatal("callback remained subscribed")
	}
}

func TestToolStartKeepsOriginalArguments(t *testing.T) {
	var stream Stream
	var received map[string]any
	stream.Subscribe(func(event Event) {
		if event.Type == agent.EventToolStart {
			received = event.ToolArgs
		}
	})
	stream.Start()
	args := map[string]any{"path": "example"}
	stream.Accept(t.Context(), agent.Event{Type: agent.EventToolStart, ToolName: "write", ToolArgs: args})
	args["per-call data"] = true
	if len(received) != 1 || received["path"] != "example" {
		t.Fatalf("changed start event: %v", received)
	}
}
