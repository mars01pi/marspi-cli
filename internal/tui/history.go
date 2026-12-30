package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/ui"
)

type HistoryItem struct {
	TurnID     string
	ToolCallID string
	Style      string
	Text       string

	// Kind=="think"：可折叠思考块；Text 为摘要，Body 为全文。
	Kind     string
	Body     string
	Expanded bool
}

// HistorySnapshot returns a copy of rendered history for adapters and tests.
func (m *Model) HistorySnapshot() []HistoryItem {
	return append([]HistoryItem(nil), m.histItems...)
}

// LiveStreamCount reports the number of currently open streamed messages.
func (m *Model) LiveStreamCount() int { return len(m.live) }

func (m *Model) pushUserInput(input string) {
	m.appendHist("user-label", i18n.T("tui.you"))
	m.pushHist("user", input)
}

func (m *Model) appendHist(style, text string) {
	m.histItems = append(m.histItems, HistoryItem{Style: style, Text: text})
}

func (m *Model) appendThink(body string) {
	body = strings.TrimSpace(body)
	if body == "" {
		return
	}
	m.histItems = append(m.histItems, HistoryItem{
		Kind:     "think",
		Style:    "thinking-summary",
		Text:     ui.CollapseThinking(body),
		Body:     body,
		Expanded: false,
	})
}

func (m *Model) pushHist(style, text string) {
	m.appendHist(style, text)
	m.rebuildViewport()
}

func (m *Model) toggleLastThink() bool {
	for i := len(m.histItems) - 1; i >= 0; i-- {
		if m.histItems[i].Kind == "think" {
			m.histItems[i].Expanded = !m.histItems[i].Expanded
			m.autoScroll = false
			m.rebuildViewport()
			if m.histItems[i].Expanded {
				m.statusBar = i18n.T("tui.thought")
			} else {
				m.statusBar = ""
			}
			return true
		}
	}
	return false
}

func (m *Model) renderHistItem(item HistoryItem) string {
	if item.Kind == "think" {
		chevron := "▸"
		if item.Expanded {
			chevron = "▾"
		}
		head := m.styleLine("thinking-summary", chevron+" "+item.Text)
		if !item.Expanded {
			return head
		}
		return head + "\n" + indentStyledLines(replThinkStyle, item.Body)
	}
	return m.styleLine(item.Style, item.Text)
}

func liveStreamTail(text string, maxLines int) string {
	if maxLines <= 0 || text == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	if len(lines) <= maxLines {
		return text
	}
	omitted := len(lines) - maxLines
	tail := strings.Join(lines[len(lines)-maxLines:], "\n")
	return fmt.Sprintf("… (%d lines above)\n%s", omitted, tail)
}

func (m *Model) rebuildViewport() {
	var b strings.Builder
	var md markdownBlock
	for i := 0; i < len(m.histItems); i++ {
		item := m.histItems[i]
		if i > 0 {
			b.WriteByte('\n')
		}
		if item.Style == "output" {
			b.WriteString(md.render(item.Text))
			continue
		}
		md = markdownBlock{}
		if (item.Style == "tool-ok" || item.Style == "tool-fail") && i+1 < len(m.histItems) && m.histItems[i+1].Style == "tool-result" {
			i++
			b.WriteString(m.renderTool(item, m.histItems[i].Text))
			continue
		}
		b.WriteString(m.renderHistItem(item))
	}
	for _, id := range m.sortedLiveIDs() {
		ls := m.live[id]
		if ls == nil || ls.text == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		text := ls.text
		title := ls.title
		if ls.style == "thinking" {
			text = liveStreamTail(text, replThinkLiveLines)
			if title == "" {
				title = i18n.T("llm.thinking")
			}
		}
		if title != "" {
			b.WriteString(m.styleLine("section", title))
			b.WriteByte('\n')
		}
		b.WriteString(m.styleLine(ls.style, text))
	}
	// Viewport clips overflowing lines. Wrap first so resizing never loses
	// the end of code, tool previews or the user's prompt.
	m.vp.SetContent(ansi.Wrap(b.String(), max(1, m.vp.Width), ""))
	if m.autoScroll {
		m.vp.GotoBottom()
	} else {
		m.vp.SetYOffset(m.vp.YOffset)
	}
}

func (m *Model) sortedLiveIDs() []string {
	if len(m.live) == 0 {
		return nil
	}
	ids := make([]string, 0, len(m.live))
	for id := range m.live {
		ids = append(ids, id)
	}
	ui.SortStreamIDs(ids)
	return ids
}
