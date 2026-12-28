package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/toolresult"
	"github.com/mars/marspi-cli/internal/ui"
)

const (
	replInputMinRows = 1
	replInputMaxRows = 6
	replStatusRows   = 1
)

const replHelpHint = "Enter send · Ctrl+B thought · PgUp/PgDn scroll · Esc stop"

var (
	replUserStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
	replSecStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("208")).Bold(true)
	replDimStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	replOutStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	replThinkStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	replToolStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("81"))
	replErrStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	replOkStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	replWarnStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	replDebugStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Italic(true)
	replSpinStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("208"))
	replBarStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Background(lipgloss.Color("235"))
	replBoxStyle        = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240"))
	replConfirmBoxStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("214")).Padding(0, 1)
	replBoldStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Bold(true)
	replCodeStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("81"))
	replThinkSumStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Italic(true)
)

// Cursor 风格密度：thinking / tool 默认折叠，突出最终 Output。
const (
	replThinkLiveLines   = 2 // 流式思考只显示末尾几行
	replToolFailPreview  = 3 // 失败时多露几行错误
	replToolOKPreviewMax = 0 // 成功默认不展开结果
)

const replConfirmPanelRows = 4

var replSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type agentEventMsg struct{ ev ui.Event }
type tickMsg time.Time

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

type liveStream struct {
	style string
	title string
	text  string
}

type Model struct {
	ctx     context.Context
	session *runtime.Session
	header  string

	vp        viewport.Model
	ta        textarea.Model
	histItems []HistoryItem
	live      map[string]*liveStream
	width     int
	height    int

	eventCh    chan ui.Event
	autoScroll bool

	running    bool
	spinIdx    int
	spinText   string
	confirmMsg string
	confirmID  uint64

	statusBar string
	quitting  bool

	streamDirty bool // 流式块文本变更，待刷新 viewport
}

func New(ctx context.Context, active *runtime.Session, header string) *Model {
	ta := textarea.New()
	ta.Placeholder = "Message…  Enter send · Shift+Enter newline"
	ta.Focus()
	ta.CharLimit = 0
	ta.SetWidth(80)
	ta.SetHeight(replInputMinRows)
	ta.ShowLineNumbers = false
	ta.Prompt = "❯ "
	// Enter 由外层提交；换行用 ctrl+j（多数终端 Shift+Enter 发 \n）或 alt+enter。
	km := textarea.DefaultKeyMap
	km.InsertNewline = key.NewBinding(key.WithKeys("ctrl+j", "alt+enter"))
	ta.KeyMap = km

	vp := viewport.New(80, 20)
	vp.SetContent("")

	return &Model{
		ctx: ctx, session: active, header: header,
		vp: vp, ta: ta,
		eventCh: make(chan ui.Event, 4096), autoScroll: true, live: map[string]*liveStream{},
		statusBar: replHelpHint,
	}
}

// HistorySnapshot returns a copy of rendered history for adapters and tests.
func (m *Model) HistorySnapshot() []HistoryItem {
	return append([]HistoryItem(nil), m.histItems...)
}

// LiveStreamCount reports the number of currently open streamed messages.
func (m *Model) LiveStreamCount() int { return len(m.live) }

func (m *Model) inputLineCount() int {
	n := strings.Count(m.ta.Value(), "\n") + 1
	if n < replInputMinRows {
		return replInputMinRows
	}
	if n > replInputMaxRows {
		return replInputMaxRows
	}
	return n
}

func (m *Model) adjustInputHeight() {
	rows := m.inputLineCount()
	if m.ta.Height() != rows {
		m.ta.SetHeight(rows)
	}
	m.resizeViewport()
}

func (m *Model) inConfirm() bool { return m.confirmID != 0 }

func (m *Model) beginConfirm(message string, id uint64) {
	m.confirmMsg = message
	m.confirmID = id
	m.ta.Reset()
	m.ta.SetHeight(replInputMinRows)
	m.ta.SetWidth(m.width - 4)
	m.ta.Prompt = "? "
	m.ta.Placeholder = "y or n"
	m.ta.Focus()
	m.statusBar = "Confirm · Y allow · N/Esc deny · Ctrl+C cancel"
	m.pushHist("confirm", message)
	m.resizeViewport()
}

func (m *Model) endConfirm(restoreStatus bool) {
	m.confirmMsg = ""
	m.confirmID = 0
	m.ta.Reset()
	m.ta.SetHeight(replInputMinRows)
	m.ta.Prompt = "❯ "
	m.ta.Placeholder = "Message…  Enter send · Shift+Enter newline"
	m.ta.Focus()
	if restoreStatus {
		if m.running {
			m.statusBar = "Running — Esc or Ctrl+C to cancel"
		} else {
			m.statusBar = replHelpHint
		}
	}
	m.resizeViewport()
}

func (m *Model) handleConfirmSubmit() (tea.Model, tea.Cmd) {
	input := strings.TrimSpace(strings.ToLower(m.ta.Value()))
	m.ta.Reset()
	switch input {
	case "y", "yes":
		return m.answerConfirm(true)
	case "n", "no":
		return m.answerConfirm(false)
	default:
		m.statusBar = "Type y or n, then Enter"
		return m, nil
	}
}

func wrapConfirmText(text string, width int) string {
	if width < 20 {
		width = 20
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return text
	}
	var lines []string
	var line strings.Builder
	for _, w := range words {
		if line.Len() == 0 {
			line.WriteString(w)
			continue
		}
		if line.Len()+1+len(w) > width {
			lines = append(lines, line.String())
			line.Reset()
			line.WriteString(w)
		} else {
			line.WriteByte(' ')
			line.WriteString(w)
		}
	}
	if line.Len() > 0 {
		lines = append(lines, line.String())
	}
	return strings.Join(lines, "\n")
}

func (m *Model) renderConfirmPanel() string {
	title := replWarnStyle.Bold(true).Render("⚠  Confirm action")
	body := replDimStyle.Render(wrapConfirmText(m.confirmMsg, m.width-8))
	hint := replDimStyle.Render("  Y / Enter = allow    N / Esc = deny")
	inner := title + "\n" + body + "\n" + hint
	return replConfirmBoxStyle.Width(m.width - 2).Render(inner)
}

func (m *Model) resizeViewport() {
	if m.width == 0 || m.height == 0 {
		return
	}
	// header(1) + input border(2) + status(1) + gaps(2)
	footer := m.inputLineCount() + replStatusRows + 5
	if m.inConfirm() {
		footer += replConfirmPanelRows
	}
	vpH := m.height - footer
	if vpH < 4 {
		vpH = 4
	}
	m.vp.Width = m.width - 2
	m.vp.Height = vpH
}

func (m *Model) Post(event ui.Event) {
	select {
	case m.eventCh <- event:
	case <-m.ctx.Done():
	}
}

func (m *Model) ListenEvents() tea.Cmd {
	return func() tea.Msg {
		select {
		case event := <-m.eventCh:
			return agentEventMsg{event}
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.tickCmd(), m.ListenEvents())
}

func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *Model) pushUserInput(input string) {
	m.pushHist("user-label", "You")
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
				m.statusBar = "Thought expanded · Ctrl+B collapse"
			} else if !strings.HasPrefix(m.statusBar, "round ") {
				m.statusBar = replHelpHint
			}
			return true
		}
	}
	return false
}

func indentStyledLines(style lipgloss.Style, text string, markdown bool) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if markdown {
			lines[i] = "  " + ui.RenderInlineMarkdown(line, style, replBoldStyle, replCodeStyle)
		} else {
			lines[i] = "  " + style.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}

func (m *Model) styleLine(style, text string) string {
	switch style {
	case "section":
		return replSecStyle.Render("• " + text)
	case "thinking":
		return indentStyledLines(replThinkStyle, text, false)
	case "thinking-summary":
		return replThinkSumStyle.Render(text)
	case "output":
		return indentStyledLines(replOutStyle, text, true)
	case "tool":
		return replToolStyle.Render(text)
	case "tool-ok":
		return replOkStyle.Render(text)
	case "tool-fail":
		return replErrStyle.Render(text)
	case "tool-result":
		return replDimStyle.Render(text)
	case "debug":
		return replDebugStyle.Render("◦ debug  " + text)
	case "user-label":
		return replUserStyle.Render(text)
	case "user":
		return replOutStyle.Render(text)
	case "error":
		return replErrStyle.Render("✗ " + text)
	case "success":
		return replOkStyle.Render("✓ " + text)
	case "warning":
		return replWarnStyle.Render("! " + text)
	case "round":
		return replDimStyle.Render(text)
	case "confirm":
		return replWarnStyle.Render("? " + text)
	default:
		return replDimStyle.Render(text)
	}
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
		return head + "\n" + indentStyledLines(replThinkStyle, item.Body, false)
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
	for i, item := range m.histItems {
		if i > 0 {
			b.WriteByte('\n')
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
	m.vp.SetContent(b.String())
	if m.autoScroll {
		m.vp.GotoBottom()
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
		m.statusBar = ev.Text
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

	switch ev.ToolStatus {
	case toolresult.Completed:
		// 成功：一行 ✓ name preview，不展开结果（对齐 Cursor 默认折叠）
		m.upgradeOrAppendTool(ev, "tool-ok", "✓ "+fallback)
		if replToolOKPreviewMax > 0 {
			show := ev.ToolResultLines
			if len(show) > replToolOKPreviewMax {
				show = show[:replToolOKPreviewMax]
			}
			for i, line := range show {
				prefix := "   "
				if i == 0 {
					prefix = "  ⎿  "
				}
				m.appendHist("tool-result", prefix+line)
			}
		}
	default:
		m.upgradeOrAppendTool(ev, "tool-fail", "✗ "+fallback)
		switch ev.ToolStatus {
		case toolresult.Denied, toolresult.Canceled, toolresult.Timeout:
			m.appendHist("warning", i18n.T("tool."+ev.ToolStatus))
		}
		show := ev.ToolResultLines
		if len(show) > replToolFailPreview {
			show = show[:replToolFailPreview]
		}
		for i, line := range show {
			prefix := "   "
			if i == 0 {
				prefix = "  ⎿  "
			}
			m.appendHist("tool-result", prefix+line)
		}
		if more := len(ev.ToolResultLines) - len(show); more > 0 {
			m.appendHist("tool-result", fmt.Sprintf("  ⎿  … %d more lines", more))
		}
	}
	m.streamDirty = true
}

func (m *Model) upgradeOrAppendTool(event ui.Event, style, text string) {
	for index := len(m.histItems) - 1; index >= 0; index-- {
		item := &m.histItems[index]
		if item.Style != "tool" || item.TurnID != event.TurnID || item.ToolCallID != event.ToolCallID {
			continue
		}
		prefix := "✓ "
		if style == "tool-fail" {
			prefix = "✗ "
		}
		item.Style = style
		item.Text = prefix + strings.TrimPrefix(item.Text, "› ")
		return
	}
	m.appendHist(style, text)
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
		m.endConfirm(false)
	}
	m.flushAllLiveStreams()
	// 保留最后一轮 token 状态，比立刻盖回 help hint 更有用。
	if !strings.HasPrefix(m.statusBar, "round ") {
		m.statusBar = replHelpHint
	}
}

func (m *Model) submit() (tea.Model, tea.Cmd) {
	if m.confirmID != 0 {
		return m.handleConfirmSubmit()
	}
	input := strings.TrimSpace(m.ta.Value())
	if input == "" {
		return m, nil
	}
	m.ta.Reset()
	m.ta.SetHeight(replInputMinRows)
	m.resizeViewport()

	if runtime.IsQuit(input) {
		m.quitting = true
		return m, tea.Quit
	}
	m.pushUserInput(input)
	done, err := m.session.Submit(m.ctx, input)
	if err != nil {
		m.pushHist("error", err.Error())
		return m, nil
	}
	m.running = true
	m.spinText = "Running…"
	m.statusBar = "Running — Esc or Ctrl+C to cancel"
	return m, func() tea.Msg {
		outcome := <-done
		event := ui.Event{Kind: ui.EvDone}
		if outcome.Err != nil && !errors.Is(outcome.Err, context.Canceled) {
			event.Text = outcome.Err.Error()
		}
		m.Post(event)
		return nil
	}
}

func (m *Model) answerConfirm(yes bool) (tea.Model, tea.Cmd) {
	if m.confirmID != 0 {
		accepted := m.session.Approve(m.confirmID, yes)
		m.endConfirm(true)
		if !accepted {
			return m, nil
		}
		if yes {
			m.pushHist("success", "Confirmed")
		} else {
			m.pushHist("warning", "Declined")
		}
	}
	return m, nil
}

func (m *Model) insertNewline(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// 先增高再插入换行，避免 height=1 时 repositionView 把第一行滚出视口。
	next := m.inputLineCount() + 1
	if next > replInputMaxRows {
		next = replInputMaxRows
	}
	if next > m.ta.Height() {
		m.ta.SetHeight(next)
		m.resizeViewport()
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.adjustInputHeight()
	return m, cmd
}

func (m *Model) scrollHistory(up bool, lines int) (tea.Model, tea.Cmd) {
	m.autoScroll = false
	if up {
		m.vp.ScrollUp(lines)
	} else {
		m.vp.ScrollDown(lines)
		if m.vp.AtBottom() {
			m.autoScroll = true
		}
	}
	return m, nil
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ta.SetWidth(msg.Width - 4)
		m.resizeViewport()
		return m, nil

	case tickMsg:
		if m.running && m.spinText != "" {
			m.spinIdx++
		}
		m.refreshStreamViewport()
		return m, m.tickCmd()

	case agentEventMsg:
		return m, m.drainAgentEvents(msg.ev)

	case tea.MouseMsg:
		if msg.Type == tea.MouseWheelUp {
			return m.scrollHistory(true, 3)
		}
		if msg.Type == tea.MouseWheelDown {
			return m.scrollHistory(false, 3)
		}

	case tea.KeyMsg:
		if m.confirmID != 0 {
			switch strings.ToLower(msg.String()) {
			case "ctrl+c":
				m.session.Cancel()
				m.endConfirm(true)
				return m, nil
			case "y":
				return m.answerConfirm(true)
			case "n":
				return m.answerConfirm(false)
			case "enter":
				return m.handleConfirmSubmit()
			case "esc":
				return m.answerConfirm(false)
			}
			var cmd tea.Cmd
			m.ta, cmd = m.ta.Update(msg)
			return m, cmd
		}

		switch msg.String() {
		case "pgup", "ctrl+u":
			return m.scrollHistory(true, m.vp.Height)
		case "pgdown", "ctrl+d":
			return m.scrollHistory(false, m.vp.Height)
		case "ctrl+b":
			if !m.toggleLastThink() {
				m.statusBar = "No thought block to expand"
			}
			return m, nil
		}

		if m.running {
			switch msg.String() {
			case "esc", "ctrl+c":
				m.session.Cancel()
				m.pushHist("warning", "Stopping…")
				return m, nil
			case "enter":
				if runtime.IsStop(strings.TrimSpace(m.ta.Value())) {
					m.session.Cancel()
					m.ta.Reset()
					m.pushHist("warning", "Stopping…")
				} else {
					m.statusBar = "Task running — Esc or /stop to cancel"
				}
				return m, nil
			}
		}

		switch msg.String() {
		case "enter":
			return m.submit()
		case "ctrl+j", "alt+enter", "shift+enter":
			return m.insertNewline(msg)
		case "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.adjustInputHeight()
	return m, cmd
}

func (m *Model) View() string {
	if m.quitting {
		return ""
	}

	var b strings.Builder
	b.WriteString(replDimStyle.Render(m.header))
	b.WriteString("\n")
	b.WriteString(m.vp.View())
	b.WriteString("\n")

	if m.inConfirm() {
		b.WriteString(m.renderConfirmPanel())
		b.WriteString("\n")
		inputBox := replBoxStyle.BorderForeground(lipgloss.Color("214")).Width(m.width - 2)
		b.WriteString(inputBox.Render(m.ta.View()))
		b.WriteString("\n")
	} else {
		b.WriteString(replBoxStyle.Width(m.width - 2).Render(m.ta.View()))
		b.WriteString("\n")
	}

	status := m.statusBar
	if m.running && m.spinText != "" {
		frame := replSpinnerFrames[m.spinIdx%len(replSpinnerFrames)]
		status = replSpinStyle.Render(frame) + " " + replSpinStyle.Render(m.spinText) + "  ·  " + status
	}
	b.WriteString(replBarStyle.Width(m.width).Render(" " + status))
	return b.String()
}
