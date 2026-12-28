package ui

// EventKind 是 TUI 渲染事件类型。
type EventKind int

const (
	EvSection EventKind = iota
	EvConfirm
	EvDone
	EvLine
	EvError
	EvSuccess
	EvWarning
	EvStatus
	EvSpinner
	EvStreamDelta
	EvStreamEnd
	EvStreamDiscard
	EvToolStart // 工具调用开始（section + 调用行，原子渲染）
	EvToolDone  // 工具调用结束（输出预览 + 结果状态，原子渲染）
)

// Event 供 Printer 向 Bubble Tea 等上层 UI 推送结构化输出。
type Event struct {
	Kind       EventKind
	ApprovalID uint64
	Title      string
	Text       string
	Style      string // thinking | output | tool | dim | user | ...

	SessionID  string
	TaskID     string
	RunID      string
	NodeID     string
	AgentID    string
	TurnID     string
	MessageID  string
	StreamID   string
	ToolCallID string

	// Body 用于可折叠块（如 thinking 全文）；Text 为折叠标题。
	Body string

	// 工具事件（EvToolStart / EvToolDone）
	ToolName        string
	ToolPreview     string // 参数摘要（单行）
	ToolOK          bool
	ToolDenied      bool
	ToolResultLines []string
}
