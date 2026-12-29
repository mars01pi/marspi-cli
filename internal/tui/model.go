package tui

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/ui"
)

const (
	replInputMinRows = 1
	replInputMaxRows = 6
	replStatusRows   = 1
)

const replHelpHint = "Enter send · / commands · @ files · Ctrl+B thought · PgUp/PgDn scroll · Esc stop"

// Cursor 风格密度：thinking / tool 默认折叠，突出最终 Output。
const (
	replThinkLiveLines   = 2 // 流式思考只显示末尾几行
	replToolFailPreview  = 3 // 失败时多露几行错误
	replToolOKPreviewMax = 0 // 成功默认不展开结果
)

var replSpinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type agentEventMsg struct{ ev ui.Event }
type tickMsg time.Time

type Model struct {
	ctx     context.Context
	session *runtime.Session
	header  string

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

func (m *Model) inputLineCount() int {
	n := m.ta.LineCount()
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

func (m *Model) resizeViewport() {
	m.syncCompletions()
	m.menu.rows = 0
	if m.width == 0 || m.height == 0 {
		return
	}
	// header(1) + input border(2) + status(1) + gaps(2)
	footer := m.inputLineCount() + replStatusRows + 5
	minHistory := 4
	if m.inConfirm() {
		footer = m.inputLineCount() + 4 + m.layoutConfirm()
		minHistory = 0
	}
	if m.width >= 16 {
		m.menu.rows = min(5, len(m.menu.matches), max(0, m.height-footer-4))
	}
	m.vp.Width = m.width - 2
	height := max(minHistory, m.height-footer-m.menu.rows)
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
