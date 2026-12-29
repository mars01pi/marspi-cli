package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/ui"
)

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

func (m *Model) View() string {
	if m.quitting {
		return ""
	}

	var b strings.Builder
	b.WriteString(replDimStyle.Render(m.header))
	b.WriteString("\n")
	b.WriteString(m.vp.View())
	b.WriteString("\n")

	if m.menu.rows > 0 {
		b.WriteString(m.menu.render(m.width))
	}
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
	switch {
	case m.menu.rows > 0:
		status = m.menu.hint(m.width)
	case m.menu.notice != "":
		status = ansi.Truncate(m.menu.notice, max(1, m.width-1), "…")
	case len(m.selectedFiles) > 0:
		status = ansi.Truncate(fmt.Sprintf(i18n.T("files.attached"), len(m.selectedFiles)), max(1, m.width-1), "…")
	}
	if m.running && m.spinText != "" {
		frame := replSpinnerFrames[m.spinIdx%len(replSpinnerFrames)]
		status = replSpinStyle.Render(frame) + " " + replSpinStyle.Render(m.spinText) + "  ·  " + status
	}
	b.WriteString(replBarStyle.Width(m.width).Render(" " + status))
	return b.String()
}
