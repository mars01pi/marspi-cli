package headless

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-core/agent"
)

type Format int

const (
	Text Format = iota
	JSON
	JSONLines
)

type usage struct {
	Input  int `json:"input_tokens"`
	Output int `json:"output_tokens"`
}

type record struct {
	Type         string           `json:"type,omitempty"`
	SessionID    string           `json:"session_id"`
	RunID        string           `json:"run_id"`
	NodeID       string           `json:"node_id,omitempty"`
	AgentID      string           `json:"agent_id,omitempty"`
	TurnID       string           `json:"turn_id,omitempty"`
	MessageID    string           `json:"message_id,omitempty"`
	ToolCallID   string           `json:"tool_call_id,omitempty"`
	Tool         string           `json:"tool,omitempty"`
	Status       string           `json:"status,omitempty"`
	Delta        string           `json:"delta,omitempty"`
	Content      string           `json:"content,omitempty"`
	Error        string           `json:"error,omitempty"`
	StopReason   agent.StopReason `json:"stop_reason,omitempty"`
	FinishReason string           `json:"finish_reason,omitempty"`
	Iterations   int              `json:"iterations,omitempty"`
	Usage        *usage           `json:"usage,omitempty"`
}

func Run(ctx context.Context, active *runtime.Session, prompt string, format Format, output io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	encoder := json.NewEncoder(output)
	var total usage
	var outputErr error
	unsubscribe := active.Subscribe(func(event events.Event) {
		if outputErr != nil {
			return
		}
		if event.Type == agent.EventLLMEnd {
			total.Input += event.Usage.PromptTokens
			total.Output += event.Usage.CompletionTokens
		}
		if event.Type == events.TaskEnd && format == Text {
			if event.Status == "completed" {
				_, outputErr = fmt.Fprintln(output, event.Result.Content)
			}
			return
		}
		if format != JSONLines && event.Type != events.TaskEnd {
			return
		}
		item := project(event, total)
		if item.Type == "" {
			return
		}
		if format == JSON {
			item.Type = ""
		}
		if err := encoder.Encode(item); err != nil {
			outputErr = err
			cancel()
		}
	})
	defer unsubscribe()
	done, err := active.SubmitPrompt(ctx, prompt)
	if err != nil {
		return err
	}
	outcome := <-done
	if outputErr != nil {
		return fmt.Errorf("write output: %w", outputErr)
	}
	return outcome.Err
}

func project(event events.Event, total usage) record {
	item := record{
		SessionID: event.SessionID, RunID: event.RunID, AgentID: event.AgentID, NodeID: event.NodeID,
		TurnID: event.TurnID, MessageID: event.MessageID, ToolCallID: event.ToolCallID, Tool: event.ToolName,
	}
	if item.RunID == "" {
		item.RunID = event.TaskID
	}
	switch event.Type {
	case events.TaskStart:
		item.Type = "run.started"
	case events.TaskEnd:
		item.Type = "run." + event.Status
		item.Status = event.Status
		item.Error = event.Text
		item.Content = event.Result.Content
		item.StopReason = event.Result.StopReason
		item.FinishReason = event.Result.FinishReason
		item.Iterations = event.Result.Iterations
		item.Usage = &total
	case agent.EventTurnStart:
		item.Type = "turn.started"
	case agent.EventTurnEnd:
		item.Type = "turn.completed"
	case agent.EventMessageStart:
		item.Type = "message.started"
	case agent.EventMessageDelta:
		if event.DeltaField == agent.DeltaContent && event.Fragment != "" {
			item.Type = "message.delta"
			item.Delta = event.Fragment
		}
	case agent.EventMessageEnd:
		item.Type = "message.completed"
		item.Content = event.Content
		item.FinishReason = event.FinishReason
	case agent.EventToolStart:
		item.Type = "tool.started"
	case agent.EventToolEnd:
		item.Type = "tool.completed"
		item.Status = "completed"
		if !event.ToolOK {
			item.Status = "failed"
		}
		if event.ToolDenied {
			item.Status = "denied"
		}
	}
	return item
}
