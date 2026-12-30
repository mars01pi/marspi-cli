package tui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/toolresult"
	"github.com/mars/marspi-cli/internal/ui"
)

type liveStream struct {
	style string
	title string
	text  string
}

func (m *Model) applyStreamDelta(ev ui.Event) {
	if m.live == nil {
		m.live = map[string]*liveStream{}
	}
	ls, ok := m.live[ev.StreamID]
	if !ok {
		ls = &liveStream{style: ev.Style, title: ev.Title}
		m.live[ev.StreamID] = ls
	}
	// Delta 已是累积全文快照，直接替换，避免 append 与 Builder 并发读写问题
	if ev.Text == ls.text {
		return
	}
	ls.text = ev.Text
	m.streamDirty = true
	if m.running && m.spinText != "" {
		m.spinText = ""
	}
}

func (m *Model) refreshStreamViewport() {
	if !m.streamDirty {
		return
	}
	m.streamDirty = false
	m.rebuildViewport()
}

func (m *Model) flushStream(ev ui.Event) {
	ls := m.live[ev.StreamID]
	if ls == nil {
		return
	}
	text := ls.text
	style := ls.style
	if style == "" {
		style = ev.Style
	}

	if style == "thinking" {
		m.appendThink(text)
		delete(m.live, ev.StreamID)
		m.streamDirty = true
		return
	}

	if ls.title != "" {
		m.appendHist("section", ls.title)
	}
	if text != "" {
		for _, line := range strings.Split(text, "\n") {
			m.appendHist(style, line)
		}
	}
	delete(m.live, ev.StreamID)
	m.streamDirty = true
}

func (m *Model) drainAgentEvents(first ui.Event) tea.Cmd {
	m.RenderEvent(first)
	for {
		select {
		case ev := <-m.eventCh:
			m.RenderEvent(ev)
		default:
			m.refreshStreamViewport()
			return m.ListenEvents()
		}
	}
}

func (m *Model) RenderEvent(ev ui.Event) {
	switch ev.Kind {
	case ui.EvDone:
		if ev.Text != "" {
			m.appendHist("error", ev.Text)
		}
		m.finishAgent()
	case ui.EvConfirm:
		m.beginConfirm(ev.Text, ev.ApprovalID)
	case ui.EvSection:
		m.appendHist("section", ev.Title)
		m.streamDirty = true
	case ui.EvLine:
		if ev.Style == "thinking-summary" {
			body := ev.Body
			if body == "" {
				body = ev.Text
			}
			m.appendThink(body)
		} else {
			m.appendHist(ev.Style, ev.Text)
		}
		m.streamDirty = true
	case ui.EvToolStart:
		// 不单独占「工具调用」小节；一行进行中状态即可。
		m.histItems = append(m.histItems, HistoryItem{Style: "tool", Text: ev.Text, TurnID: ev.TurnID, ToolCallID: ev.ToolCallID})
		m.streamDirty = true
	case ui.EvToolDone:
		m.renderToolDone(ev)
	case ui.EvStreamDelta:
		m.applyStreamDelta(ev)
	case ui.EvStreamDiscard:
		delete(m.live, ev.StreamID)
		m.streamDirty = true
	case ui.EvStreamEnd:
		m.flushStream(ev)
	case ui.EvError:
		m.appendHist("error", ev.Text)
		m.streamDirty = true
	case ui.EvSuccess:
		m.appendHist("success", ev.Text)
		m.streamDirty = true
	case ui.EvWarning:
		m.appendHist("warning", ev.Text)
		m.streamDirty = true
	case ui.EvStatus:
		m.usage = singleLine(ev.Text)
	case ui.EvSpinner:
		if ev.Style == "start" {
			m.spinText = ev.Text
		} else {
			m.spinText = ""
		}
	}
}

func (m *Model) renderToolDone(ev ui.Event) {
	name := ev.ToolName
	if name == "" {
		name = "tool"
	}
	fallback := name
	if p := strings.TrimSpace(ev.ToolPreview); p != "" {
		fallback += "  " + truncateRunes(p, 72)
	}

	style, marker := "tool-fail", "✗ "
	switch ev.ToolStatus {
	case toolresult.Completed:
		style, marker = "tool-ok", "✓ "
	case toolresult.Denied, toolresult.Canceled, toolresult.Timeout:
		marker = "✗ " + i18n.T("tool."+ev.ToolStatus) + " · "
	}
	index := len(m.histItems)
	for i := index - 1; i >= 0; i-- {
		item := m.histItems[i]
		if item.Style == "tool" && item.TurnID == ev.TurnID && item.ToolCallID == ev.ToolCallID {
			fallback = strings.TrimPrefix(item.Text, "› ")
			index = i
			break
		}
	}
	header := HistoryItem{Style: style, Text: marker + fallback, TurnID: ev.TurnID, ToolCallID: ev.ToolCallID}
	if index == len(m.histItems) {
		m.histItems = append(m.histItems, header)
	} else {
		m.histItems[index] = header
	}
	// Keep the event's bounded preview beside its own call even when other
	// agents have started tools in the meantime.
	if preview := strings.TrimRight(strings.Join(ev.ToolResultLines, "\n"), "\r\n"); preview != "" {
		m.histItems = slices.Insert(m.histItems, index+1, HistoryItem{
			Style: "tool-result", Text: preview,
			TurnID: ev.TurnID, ToolCallID: ev.ToolCallID,
		})
	}
	m.streamDirty = true
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func (m *Model) flushAllLiveStreams() {
	for _, id := range m.sortedLiveIDs() {
		ls := m.live[id]
		if ls == nil {
			continue
		}
		if ls.style == "thinking" {
			m.appendThink(ls.text)
			continue
		}
		if ls.title != "" {
			m.appendHist("section", ls.title)
		}
		if ls.text != "" {
			for _, line := range strings.Split(ls.text, "\n") {
				m.appendHist(ls.style, line)
			}
		}
	}
	m.live = map[string]*liveStream{}
	m.streamDirty = false
	m.rebuildViewport()
}

func (m *Model) finishAgent() {
	m.running = false
	m.spinText = ""
	if m.inConfirm() {
		m.endConfirm()
	}
	m.flushAllLiveStreams()
	// The user may have started another draft while this task was running.
	m.resizeViewport()
	m.statusBar = ""
}
