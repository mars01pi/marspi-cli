package ui

import (
	"fmt"
	"strings"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-core/agent"
)

func streamID(messageID string, field agent.DeltaField) string {
	if field == agent.DeltaReasoning {
		return messageID + "-0-reasoning"
	}
	return messageID + "-1-content"
}

func RenderAgentEvent(post func(Event), ev events.Event) {
	send := func(output Event) {
		output.SessionID, output.TaskID = ev.SessionID, ev.TaskID
		output.RunID, output.NodeID, output.AgentID = ev.RunID, ev.NodeID, ev.AgentID
		output.TurnID, output.MessageID, output.ToolCallID = ev.TurnID, ev.MessageID, ev.ToolCallID
		post(output)
	}
	switch ev.Type {
	case agent.EventRunStart, agent.EventRunEnd:
	case agent.EventTurnStart:
		label := fmt.Sprintf("── round %d ──", ev.Iteration)
		if ev.AgentID != "" {
			label = ev.AgentID + " " + label
		}
		send(Event{Kind: EvLine, Text: label, Style: "round"})
	case agent.EventTurnEnd:
	case agent.EventLLMStart:
		send(Event{Kind: EvSpinner, Text: ev.Text, Style: "start"})
	case agent.EventLLMEnd:
		send(Event{Kind: EvSpinner, Style: "stop"})
		if ev.MaxContext > 0 {
			pct := ev.ContextTokens * 100 / ev.MaxContext
			send(Event{Kind: EvStatus, Text: fmt.Sprintf("round %d | %s in / %s out | ctx %d%%",
				ev.Iteration, fmtK(ev.Usage.PromptTokens), fmtK(ev.Usage.CompletionTokens), pct)})
		}
	case agent.EventMessageStart:
	case agent.EventMessageDelta:
		style := "output"
		title := i18n.T("llm.output")
		if ev.DeltaField == agent.DeltaReasoning {
			style = "thinking"
			title = i18n.T("llm.thinking")
		}
		if ev.AgentID != "" {
			title = ev.AgentID + " · " + title
		}
		id := streamID(ev.MessageID, ev.DeltaField)
		send(Event{Kind: EvStreamDelta, StreamID: id, Text: ev.Delta, Style: style, Title: title})
	case agent.EventMessageEnd:
		if ev.Streamed {
			// 始终按 reasoning → content 顺序 flush；无对应 live 块时 flushStream 会 no-op。
			send(Event{Kind: EvStreamEnd, StreamID: streamID(ev.MessageID, "reasoning"), Style: "thinking", Title: i18n.T("llm.thinking")})
			send(Event{Kind: EvStreamEnd, StreamID: streamID(ev.MessageID, "content"), Style: "output", Title: i18n.T("llm.output")})
			return
		}
		for _, field := range []agent.DeltaField{agent.DeltaReasoning, agent.DeltaContent} {
			send(Event{Kind: EvStreamDiscard, StreamID: streamID(ev.MessageID, field)})
		}
		if ev.Reasoning != "" {
			send(Event{
				Kind:  EvLine,
				Text:  CollapseThinking(ev.Reasoning),
				Style: "thinking-summary",
				Body:  ev.Reasoning,
			})
		}
		if ev.Content != "" {
			send(Event{Kind: EvSection, Title: i18n.T("llm.output")})
			for _, line := range strings.Split(ev.Content, "\n") {
				send(Event{Kind: EvLine, Text: line, Style: "output"})
			}
		}
	case agent.EventToolStart:
		line := "› " + ev.ToolName
		if ev.AgentID != "" {
			line = "› " + ev.AgentID + " · " + ev.ToolName
		}
		if ev.ToolPreview != "" {
			line += "  " + truncateRunes(ev.ToolPreview, 72)
		}
		send(Event{Kind: EvToolStart, Text: line, Style: "tool", ToolName: ev.ToolName, ToolPreview: ev.ToolPreview})
	case agent.EventToolUpdate:
		if ev.Text != "" {
			send(Event{Kind: EvSpinner, Text: ev.Text, Style: "start"})
		}
	case agent.EventToolEnd:
		send(Event{
			Kind:            EvToolDone,
			ToolName:        ev.ToolName,
			ToolPreview:     ev.ToolPreview,
			ToolOK:          ev.ToolOK,
			ToolDenied:      ev.ToolDenied,
			ToolResultLines: ev.ToolResultLines,
		})
	case agent.EventWarn:
		send(Event{Kind: EvWarning, Text: ev.Text})
	case agent.EventError:
		send(Event{Kind: EvError, Text: ev.Text})
	}
}

func truncateLines(lines []string, max int) []string {
	if len(lines) <= max {
		return lines
	}
	return append(lines[:max], fmt.Sprintf("… (%d more lines)", len(lines)-max))
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func CollapseThinking(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return i18n.T("llm.thinking.done_empty")
	}
	lines := 1
	if n := strings.Count(text, "\n"); n > 0 {
		lines = n + 1
	}
	return fmt.Sprintf(i18n.T("llm.thinking.done"), lines)
}
