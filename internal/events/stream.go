package events

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/mars/marspi-cli/internal/toolresult"
	"github.com/mars/marspi-core/agent"
)

const (
	TaskStart agent.EventType = "task_start"
	TaskEnd   agent.EventType = "task_end"
)

type Event struct {
	agent.Event
	SessionID string
	TaskID    string
	TurnID    string
	MessageID string
	Fragment  string
	Status    string
	ExitCode  *int // Set only for a normal shell exit, including zero.
}

type Handler func(Event)

type subscription struct {
	receive Handler
}

type source struct {
	run, node, agent string
}

type turn struct {
	id        string
	message   string
	content   string
	reasoning string
}

type Stream struct {
	subscribers sync.Mutex
	listeners   []*subscription

	dispatch  sync.Mutex
	sessionID string
	taskID    string
	turns     map[source]*turn
	sequence  int
}

func (stream *Stream) Subscribe(handler Handler) func() {
	if handler == nil {
		return func() {}
	}
	entry := &subscription{receive: handler}
	stream.subscribers.Lock()
	stream.listeners = append(stream.listeners, entry)
	stream.subscribers.Unlock()
	return func() {
		stream.subscribers.Lock()
		defer stream.subscribers.Unlock()
		stream.listeners = slices.DeleteFunc(stream.listeners, func(item *subscription) bool { return item == entry })
	}
}

func (stream *Stream) send(event Event) {
	stream.subscribers.Lock()
	listeners := slices.Clone(stream.listeners)
	stream.subscribers.Unlock()
	for _, listener := range listeners {
		listener.receive(event)
	}
}

func (stream *Stream) Start() {
	stream.dispatch.Lock()
	defer stream.dispatch.Unlock()
	if stream.sessionID == "" {
		stream.sessionID = rand.Text()
	}
	stream.taskID = rand.Text()
	stream.turns = make(map[source]*turn)
	stream.send(Event{Event: agent.Event{Type: TaskStart}, SessionID: stream.sessionID, TaskID: stream.taskID, Status: "running"})
}

func (stream *Stream) Finish(result agent.RunResult, err error) {
	stream.dispatch.Lock()
	defer stream.dispatch.Unlock()
	event := Event{Event: agent.Event{Type: TaskEnd, Result: &result}, SessionID: stream.sessionID, TaskID: stream.taskID, Status: "completed"}
	if err != nil {
		event.Text = err.Error()
		switch {
		case errors.Is(err, context.Canceled):
			event.Status = "canceled"
		case errors.Is(err, context.DeadlineExceeded):
			event.Status = "timeout"
		default:
			event.Status = "failed"
		}
	}
	stream.send(event)
	stream.turns = nil
}

func (stream *Stream) nextID() string {
	stream.sequence++
	return fmt.Sprintf("%s-%08d", stream.taskID, stream.sequence)
}

func (stream *Stream) Accept(ctx context.Context, raw agent.Event) {
	stream.dispatch.Lock()
	defer stream.dispatch.Unlock()
	if stream.turns == nil {
		return
	}
	if raw.RunID == "" {
		raw.RunID = stream.taskID
	}
	key := source{raw.RunID, raw.NodeID, raw.AgentID}
	current := stream.turns[key]
	event := Event{Event: raw, SessionID: stream.sessionID, TaskID: stream.taskID}
	switch raw.Type {
	case agent.EventRunStart, agent.EventRunEnd:
		delete(stream.turns, key)
		stream.send(event)
		return
	case agent.EventTurnStart:
		current = nil
	}
	if current == nil {
		current = &turn{id: stream.nextID()}
		stream.turns[key] = current
	}
	event.TurnID = current.id
	switch raw.Type {
	case agent.EventToolStart:
		// Tools may use the call map for transient data between Confirm and Run.
		event.ToolArgs = maps.Clone(raw.ToolArgs)
	case agent.EventToolEnd:
		event.Status, event.ExitCode = toolresult.FromEvent(raw, ctx.Err())
	case agent.EventMessageStart, agent.EventMessageDelta, agent.EventMessageEnd:
		if raw.Type == agent.EventMessageStart || current.message == "" {
			current.message = stream.nextID()
			current.content, current.reasoning = "", ""
		}
		event.MessageID = current.message
		if raw.Type == agent.EventMessageDelta {
			previous := &current.content
			if raw.DeltaField == agent.DeltaReasoning {
				previous = &current.reasoning
			}
			event.Fragment = strings.TrimPrefix(raw.Delta, *previous)
			*previous = raw.Delta
		}
		if raw.Type == agent.EventMessageEnd {
			current.message, current.content, current.reasoning = "", "", ""
		}
	}
	stream.send(event)
}
