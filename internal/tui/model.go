package tui

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/ui"
)

const (
	replInputMinRows = 1
	replInputMaxRows = 6
	replStatusRows   = 1
)

// Cursor 风格密度：thinking / tool 默认折叠，突出最终 Output。
const (
	replThinkLiveLines  = 2 // 流式思考只显示末尾几行
	replToolFailPreview = 3 // 失败时多露几行错误
)

var replSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type agentEventMsg struct{ ev ui.Event }
type tickMsg time.Time

type Model struct {
	ctx       context.Context
	session   *runtime.Session
	workspace Workspace

	vp            viewport.Model
	ta            textarea.Model
	menu          completionMenu
	index         *fileIndex
	selectedFiles []string
	histItems     []HistoryItem
	live          map[string]*liveStream
	width         int
	height        int

	eventCh    chan ui.Event
	autoScroll bool

	running     bool
	spinIdx     int
	spinText    string
	confirmView viewport.Model
	confirmMsg  string
	confirmID   uint64

	statusBar string
	usage     string
	showTools bool
	quitting  bool

	streamDirty bool // 流式块文本变更，待刷新 viewport
}

func New(ctx context.Context, active *runtime.Session, workspace Workspace) *Model {
	ta := textarea.New()
	ta.Placeholder = i18n.T("tui.prompt")
	ta.Focus()
	ta.CharLimit = 0
	ta.SetHeight(replInputMinRows)
	ta.ShowLineNumbers = false
	ta.Prompt = "❯ "
	ta.FocusedStyle.Prompt = accentStyle
	ta.FocusedStyle.Placeholder = replDimStyle
	ta.FocusedStyle.CursorLine = replOutStyle
	ta.SetWidth(80)
	// Enter 由外层提交；换行用 ctrl+j（多数终端 Shift+Enter 发 \n）或 alt+enter。
	km := textarea.DefaultKeyMap
	km.InsertNewline = key.NewBinding(key.WithKeys("ctrl+j", "alt+enter"))
	ta.KeyMap = km

	vp := viewport.New(80, 20)
	vp.SetContent("")

	return &Model{
		ctx: ctx, session: active, workspace: workspace.forDisplay(),
		vp: vp, ta: ta,
		eventCh: make(chan ui.Event, 4096), autoScroll: true, live: map[string]*liveStream{},
	}
}

func (m *Model) atDraftEnd(input string) bool {
	if m.ta.Line() != m.ta.LineCount()-1 {
		return false
	}
	line := input[strings.LastIndexByte(input, '\n')+1:]
	info := m.ta.LineInfo()
	return info.StartColumn+info.ColumnOffset == utf8.RuneCountInString(line)
}

func (m *Model) inputLimit() int {
	return min(replInputMaxRows, max(1, m.height-6))
}

func (m *Model) inputLineCount() int {
	limit := m.inputLimit()
	if m.ta.LineCount() >= limit {
		return limit
	}
	rows := 0
	for i, line := range strings.Split(m.ta.Value(), "\n") {
		if i == m.ta.Line() {
			rows += max(1, m.ta.LineInfo().Height)
		} else {
			rows += 1 + strings.Count(ansi.Hardwrap(ansi.Wordwrap(line, max(1, m.ta.Width()), ""), max(1, m.ta.Width()), true), "\n")
		}
	}
	return min(rows, limit)
}

func (m *Model) adjustInputHeight() {
	rows := m.inputLineCount()
	if m.ta.Height() != rows {
		m.ta.SetHeight(rows)
		// Bubbles may have scrolled the first line out before the editor
		// grew. Reset the viewport only when the cursor is at the end.
		if value := m.ta.Value(); rows < m.inputLimit() && m.atDraftEnd(value) {
			m.ta.SetValue(value)
		}
	}
	// Bubbles positions the cursor against the previous frame. Once the
	// editor is full, refresh its wrapped lines before positioning it again
	// so a large paste or a narrower window keeps the cursor visible.
	if rows == m.inputLimit() {
		m.ta.View()
		m.ta, _ = m.ta.Update(nil)
	}
	m.resizeViewport()
}

func (m *Model) resizeViewport() {
	m.syncCompletions()
	m.menu.rows = 0
	if m.width == 0 || m.height == 0 {
		return
	}
	// One header, two input borders and one status row.
	footer := m.ta.Height() + replStatusRows + 3 + m.headerGap()
	if m.inConfirm() {
		footer += m.layoutConfirm()
	}
	if m.width >= 16 {
		m.menu.rows = min(5, len(m.menu.matches), max(0, m.height-footer-4))
	}
	m.vp.Width = max(1, m.width-2)
	height := max(0, m.height-footer-m.menu.rows)
	if m.vp.Height != height {
		m.vp.Height = height
		if m.autoScroll {
			m.vp.GotoBottom()
		}
	}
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
