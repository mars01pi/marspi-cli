package cmd

import (
	"strings"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/toolresult"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
)

type consoleStreamState struct {
	spinnerStopped bool
	thinkingOpen   bool
	outputOpen     bool
}

// ConsoleSink 将 agent 事件渲染到 Printer（plain REPL / 非 TUI 模式）。
func ConsoleSink(p *ui.Printer) events.Handler {
	if p == nil {
		return func(events.Event) {}
	}
	streams := map[string]*consoleStreamState{}
	return func(event events.Event) {
		ev := event.Event
		switch ev.Type {
		case events.TaskEnd:
			clear(streams)
		case agent.EventRunStart:
		case agent.EventRunEnd:
		case agent.EventTurnStart:
			if !p.TUIMode() {
				if ev.AgentID != "" {
					p.Text(ev.AgentID)
				}
				p.RoundMarker(ev.Iteration)
			}
		case agent.EventTurnEnd:
		case agent.EventLLMStart:
			p.StartSpinner(ev.Text)
		case agent.EventLLMEnd:
			p.EndSpinner()

			p.TokenUsage(ev.Iteration, ev.Usage.PromptTokens, ev.Usage.CompletionTokens,
				ev.ContextTokens, ev.MaxContext)
		case agent.EventMessageStart:
			streams[event.MessageID] = &consoleStreamState{}
		case agent.EventMessageDelta:
			if p.TUIMode() {
				return
			}
			stream := streams[event.MessageID]
			if stream == nil {
				stream = &consoleStreamState{}
				streams[event.MessageID] = stream
			}
			stream.onDelta(p, event)
		case agent.EventMessageEnd:
			if p.TUIMode() {
				return
			}
			if stream := streams[event.MessageID]; stream != nil {
				delete(streams, event.MessageID)
				stream.finishPlain(p)
			}
			if ev.Streamed {
				return
			}
			if ev.Reasoning != "" {
				p.Thinking(ev.Reasoning)
			}
			if ev.Content != "" {
				p.Output(ev.Content)
			}
		case agent.EventToolStart:
			if p.TUIMode() {
				return
			}
			renderToolStartPlain(p, ev)
		case agent.EventToolUpdate:
			if p.TUIMode() {
				return
			}
			if ev.Text != "" {
				p.StartSpinner(ev.Text)
			}
		case agent.EventToolEnd:
			if p.TUIMode() {
				return
			}
			renderToolEndPlain(p, event)
		case agent.EventWarn:
			p.Warning(ev.Text)
		case agent.EventError:
			reportError(p, ev.Text)
		}
	}
}

func (s *consoleStreamState) onDelta(p *ui.Printer, ev events.Event) {
	if !s.spinnerStopped {
		p.EndSpinner()
		s.spinnerStopped = true
	}
	switch ev.DeltaField {
	case agent.DeltaReasoning:
		if !s.thinkingOpen {
			s.thinkingOpen = true
			p.Section(i18n.T("llm.thinking"))
		}
		if ev.Fragment != "" {
			streamPrint(p, ui.Dim+ev.Fragment+ui.Reset)
		}
	case agent.DeltaContent:
		if !s.outputOpen {
			s.outputOpen = true
			p.Section(i18n.T("llm.output"))
		}
		if ev.Fragment != "" {
			streamPrint(p, ui.Soft+ev.Fragment+ui.Reset)
		}
	}
}

func (s *consoleStreamState) finishPlain(p *ui.Printer) {
	if s.thinkingOpen || s.outputOpen {
		streamPrint(p, "\n")
	}
}

func streamPrint(p *ui.Printer, text string) {
	if !p.TUIMode() {
		p.Raw(text)
	}
}

func reportError(console *ui.Printer, msg string) {
	first, rest, _ := strings.Cut(msg, "\n")
	console.Error(first)
	if rest != "" {
		console.Text(rest)
	}
	prefix := ui.Red + "✗ " + first + ui.Reset
	console.Diagnostic(prefix + "\n")
	if rest != "" {
		console.Diagnostic(ui.Dim + rest + ui.Reset + "\n")
	}
}

func llmSpinnerText() string { return "Request..." }

func renderToolStartPlain(p *ui.Printer, ev agent.Event) {
	p.Section(i18n.T("tool.call"))
	line := ui.C("› ", ui.Grey) + ui.C(ev.ToolName, ui.Cyan)
	if ev.ToolPreview != "" {
		line += "  " + ui.C(ev.ToolPreview, ui.Grey)
	}
	p.Text(line)
}

func renderToolEndPlain(p *ui.Printer, ev events.Event) {
	if len(ev.ToolResultLines) > 0 || ev.Status != toolresult.Denied {
		renderToolPreviewPlain(p, ev.ToolResultLines)
	}
	switch ev.Status {
	case toolresult.Denied, toolresult.Canceled, toolresult.Timeout:
		p.Warning(i18n.T("tool." + ev.Status))
	case toolresult.Completed:
		p.Success(i18n.T("tool.result.ok"))
	default:
		p.Error(i18n.T("tool.result.fail"))
	}
}

func renderToolPreviewPlain(p *ui.Printer, lines []string) {
	if len(lines) == 0 {
		p.Text("  " + ui.C("⎿  (no output)", ui.Dim))
		return
	}
	for i, line := range lines {
		if i == 0 {
			p.Text("  " + ui.C("⎿  "+line, ui.Dim))
		} else {
			p.Text("     " + ui.C(line, ui.Dim))
		}
	}
}
