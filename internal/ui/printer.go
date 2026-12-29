package ui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/mars/marspi-cli/internal/i18n"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func stripANSI(s string) string { return ansi.Strip(s) }

// Printer 负责所有终端输出，内含并发安全的 spinner。
type Printer struct {
	mu       sync.Mutex
	running  bool
	message  string
	stopCh   chan struct{}
	doneCh   chan struct{}
	readLine func() (string, error)
	output   io.Writer
	error    io.Writer
	hooks    *Hooks
}

// Console 是进程级默认 Printer。
var Console = NewPrinter()

// NewPrinter 创建一个 Printer。
func NewPrinter() *Printer {
	return NewPrinterWithStreams(os.Stdin, os.Stdout, os.Stderr)
}

// NewPrinterWithIO 创建使用指定输入和输出流的 Printer。
func NewPrinterWithIO(input io.Reader, output io.Writer) *Printer {
	return NewPrinterWithStreams(input, output, os.Stderr)
}

// NewPrinterWithStreams 创建使用指定输入、输出和诊断流的 Printer。
func NewPrinterWithStreams(input io.Reader, output, errorOutput io.Writer) *Printer {
	if input == nil {
		input = os.Stdin
	}
	if output == nil {
		output = os.Stdout
	}
	if errorOutput == nil {
		errorOutput = os.Stderr
	}
	p := &Printer{output: output, error: errorOutput}
	p.SetInput(context.Background(), input)
	return p
}

// SetInput shares the same buffered input between the prompt and approvals.
// Check cancellation even when a reply is already buffered.
func (p *Printer) SetInput(ctx context.Context, input io.Reader) {
	reader := bufio.NewReader(input)
	p.readLine = func() (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		line, err := reader.ReadString('\n')
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return line, err
	}
}

// SetHooks 配置 TUI 转发；hooks 为 nil 时恢复标准输出模式。
func (p *Printer) SetHooks(hooks *Hooks) { p.hooks = hooks }

func (p *Printer) emit(ev Event) {
	if p.hooks != nil && p.hooks.OnEvent != nil {
		p.hooks.OnEvent(ev)
	}
}

func (p *Printer) stdoutEnabled() bool {
	return p.hooks == nil || !p.hooks.Silent
}

// TUIMode 是否处于 TUI 静默输出模式。
func (p *Printer) TUIMode() bool {
	return p.hooks != nil && p.hooks.Silent
}

// Raw writes a fragment to the configured output stream.
func (p *Printer) Raw(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = fmt.Fprint(p.output, text)
}

// Diagnostic writes a fragment to the configured diagnostic stream.
func (p *Printer) Diagnostic(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = fmt.Fprint(p.error, text)
}

func (p *Printer) clearSpinnerLine() { _, _ = fmt.Fprint(p.output, "\r\033[K") }

func (p *Printer) renderFrame(frame string) {
	_, _ = fmt.Fprint(p.output, "\r"+C(frame, Orange)+" "+C(p.message, Orange))
}

// writeLine 输出一行，spinner 运行时先清行再恢复。
func (p *Printer) writeLine(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLineLocked(text)
}

func (p *Printer) writeLineLocked(text string) {
	if p.running && p.stdoutEnabled() {
		p.clearSpinnerLine()
	}
	if p.stdoutEnabled() {
		_, _ = fmt.Fprintln(p.output, text)
	}
	// TUI 侧必须收到无 ANSI 的纯文本，否则 lipgloss 宽度计算与叠色会乱。
	p.emit(Event{Kind: EvLine, Text: stripANSI(text), Style: "dim"})
	if p.running && p.stdoutEnabled() {
		p.renderFrame("⠋")
	}
}

// Section 打印一个小节标题。
func (p *Printer) Section(title string) {
	p.emit(Event{Kind: EvSection, Title: title})
	if !p.stdoutEnabled() {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLineLocked("")
	p.writeLineLocked(C("• "+title, Orange))
}

// ToolCall 打印工具调用抬头。TUI 由 agent 事件渲染，此处静默以免双份刷屏。
func (p *Printer) ToolCall(name, desc string) {
	if p.TUIMode() {
		return
	}
	p.Section(i18n.T("tool.call"))
	line := "› " + name + "  " + desc
	p.emit(Event{Kind: EvLine, Text: line, Style: "tool"})
	p.writeLineStdout(C("› ", Grey) + C(name, Cyan) + "  " + C(desc, Grey))
}

// ToolResult 打印工具执行结果标记。
func (p *Printer) ToolResult(ok bool) {
	if p.TUIMode() {
		return
	}
	key := "tool.result.ok"
	icon, color := "✓", Green
	if !ok {
		key, icon, color = "tool.result.fail", "✗", Red
	}
	msg := i18n.T(key)
	if ok {
		p.emit(Event{Kind: EvSuccess, Text: msg})
	} else {
		p.emit(Event{Kind: EvError, Text: msg})
	}
	p.writeLineStdout("  " + C(icon, color) + C(msg, Grey))
}

// ToolPreview 打印工具 stdout 预览（对齐 ⎿ 前缀格式）。
func (p *Printer) ToolPreview(lines []string) {
	if p.TUIMode() {
		return
	}
	if len(lines) == 0 {
		p.emit(Event{Kind: EvLine, Text: "⎿  (no output)", Style: "tool-result"})
		p.writeLineStdout("  " + C("⎿  (no output)", Dim))
		return
	}
	for i, line := range lines {
		if i == 0 {
			p.emit(Event{Kind: EvLine, Text: "⎿  " + line, Style: "tool-result"})
			p.writeLineStdout("  " + C("⎿  "+line, Dim))
		} else {
			p.emit(Event{Kind: EvLine, Text: "   " + line, Style: "tool-result"})
			p.writeLineStdout("     " + C(line, Dim))
		}
	}
}

// Thinking 打印模型思考内容。
func (p *Printer) Thinking(content string) {
	if p.TUIMode() {
		return
	}
	p.Section(i18n.T("llm.thinking"))
	for _, line := range strings.Split(content, "\n") {
		line = stripANSI(line)
		p.emit(Event{Kind: EvLine, Text: line, Style: "thinking"})
		p.writeLine("  " + C(line, Grey))
	}
}

// Output 打印模型输出内容。
func (p *Printer) Output(content string) {
	if p.TUIMode() {
		return
	}
	p.Section(i18n.T("llm.output"))
	for _, line := range strings.Split(content, "\n") {
		p.emit(Event{Kind: EvLine, Text: line, Style: "output"})
		p.writeLine("  " + C(line, Soft))
	}
}

// Error 打印错误消息。
func (p *Printer) Error(msg string) {
	p.emit(Event{Kind: EvError, Text: msg})
	if p.stdoutEnabled() {
		p.writeLineStdout(C("✗ ", Red) + C(msg, Grey))
	}
}

// Warning 打印警告消息。
func (p *Printer) Warning(msg string) {
	p.emit(Event{Kind: EvWarning, Text: msg})
	if p.stdoutEnabled() {
		p.writeLineStdout(C("! ", Yellow) + C(msg, Grey))
	}
}

// Success 打印成功消息。
func (p *Printer) Success(msg string) {
	p.emit(Event{Kind: EvSuccess, Text: msg})
	if p.stdoutEnabled() {
		p.writeLineStdout(C("✓ ", Green) + C(msg, Grey))
	}
}

// Text 打印灰色文本。
func (p *Printer) Text(msg string) {
	p.emit(Event{Kind: EvLine, Text: msg, Style: "dim"})
	if p.stdoutEnabled() {
		p.writeLineStdout(C(msg, Grey))
	}
}

// writeLineStdout 只写 stdout，不再二次 emit（调用方已 emit 过干净文本）。
func (p *Printer) writeLineStdout(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running {
		p.clearSpinnerLine()
	}
	_, _ = fmt.Fprintln(p.output, text)
	if p.running {
		p.renderFrame("⠋")
	}
}

// RoundMarker 在 TUI 中标记 agent 迭代轮次。
func (p *Printer) RoundMarker(n int) {
	text := fmt.Sprintf("── round %d ──", n)
	p.emit(Event{Kind: EvLine, Text: text, Style: "round"})
	if p.stdoutEnabled() {
		p.writeLineStdout(C(text, Grey))
	}
}

// Separator 打印分隔线。
func (p *Printer) Separator() {
	p.writeLine(Dim + strings.Repeat("─", 80) + Reset)
}

func fmtK(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

func pctColor(percent int) string {
	switch {
	case percent < 50:
		return Green
	case percent < 70:
		return Yellow
	default:
		return Red
	}
}

// TokenUsage 打印一轮的 token 使用与上下文占用。
func (p *Printer) TokenUsage(iteration, inTok, outTok, ctxTok, maxCtx int) {
	percent := 0
	if maxCtx > 0 {
		percent = ctxTok * 100 / maxCtx
	}
	status := fmt.Sprintf("round %d | %s in / %s out | ctx %d%%",
		iteration, fmtK(inTok), fmtK(outTok), percent)
	p.emit(Event{Kind: EvStatus, Text: status})
	if !p.stdoutEnabled() {
		return
	}
	p.writeLine("")
	p.writeLine(
		C(fmt.Sprintf("%s: %d | %s: %s in / %s out |  ctx: ",
			i18n.T("context.round"), iteration, i18n.T("context.tokens_in_out"),
			fmtK(inTok), fmtK(outTok)), Grey) +
			C(fmt.Sprintf("%d%%", percent), pctColor(percent)))
}

// CompactStatus 打印上下文压缩的前后状态。
func (p *Printer) CompactStatus(before, after, maxCtx int, strategy string) {
	saved := before - after
	percent := 0
	if maxCtx > 0 {
		percent = after * 100 / maxCtx
	}
	p.Section(i18n.T("context.compact"))
	p.writeLine("  " + C(i18n.T("context.compact.strategy"), Grey) + " " + C(strategy, Orange))
	p.writeLine(fmt.Sprintf("  %s %s %s %s %s",
		C("tokens", Grey), C(fmt.Sprintf("%d", before), Red), C("→", Grey),
		C(fmt.Sprintf("%d", after), Green), C(fmt.Sprintf("(-%d)", saved), Orange)))
	p.writeLine("  " + C("context", Grey) + " " + C(fmt.Sprintf("%d%%", percent), pctColor(percent)))
}

func (p *Printer) ReadLine() (string, error) {
	return p.readLine()
}

// PromptApply 询问用户 y/n 确认，返回是否同意。
func (p *Printer) PromptApply(message string) bool {
	if p.hooks != nil && p.hooks.Confirm != nil {
		return p.hooks.Confirm(message)
	}
	if title, details, ok := strings.Cut(message, "\n"); ok {
		p.Raw(C(title, Yellow) + "\n")
		for line := range strings.SplitSeq(details, "\n") {
			switch {
			case strings.HasPrefix(line, "+"):
				line = C(line, Green)
			case strings.HasPrefix(line, "-"):
				line = C(line, Red)
			case strings.HasPrefix(line, "@@"):
				line = C(line, Cyan)
			}
			p.Raw(line + "\n")
		}
		message = i18n.T("approval.title")
	}
	for {
		p.Raw(fmt.Sprintf("%s%s [y/n]: %s", Yellow, message, Reset))
		line, err := p.ReadLine()
		if err != nil {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return true
		case "n", "no":
			return false
		default:
			p.Raw("input y or n\n")
		}
	}
}

// StartSpinner 启动后台 spinner。
func (p *Printer) StartSpinner(message string) {
	p.emit(Event{Kind: EvSpinner, Text: message, Style: "start"})
	if p.hooks != nil && p.hooks.Silent {
		return
	}
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return
	}
	if message == "" {
		message = "Running..."
	}
	p.running = true
	p.message = message
	p.stopCh = make(chan struct{})
	p.doneCh = make(chan struct{})
	stop, done := p.stopCh, p.doneCh
	p.mu.Unlock()

	go func() {
		defer close(done)
		i := 0
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				p.mu.Lock()
				if p.running {
					p.renderFrame(spinnerFrames[i%len(spinnerFrames)])
				}
				p.mu.Unlock()
				i++
			}
		}
	}()
}

// EndSpinner 停止 spinner 并清行。
func (p *Printer) EndSpinner() {
	p.emit(Event{Kind: EvSpinner, Style: "stop"})
	if p.hooks != nil && p.hooks.Silent {
		return
	}
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return
	}
	p.running = false
	close(p.stopCh)
	done := p.doneCh
	p.mu.Unlock()

	<-done
	p.mu.Lock()
	p.clearSpinnerLine()
	_, _ = fmt.Fprintln(p.output) // 换行，避免后续输出与 spinner 行重叠
	p.mu.Unlock()
}
