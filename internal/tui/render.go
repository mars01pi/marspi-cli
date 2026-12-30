package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	accentStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("209")).Bold(true)
	replUserStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("81")).Bold(true)
	replSecStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("208")).Bold(true)
	replDimStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	replOutStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	replThinkStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	replToolStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("81"))
	replErrStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	replOkStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	replWarnStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	replDebugStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Italic(true)
	replSpinStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("208"))
	replBoxStyle        = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("67")).Padding(0, 1)
	replConfirmBoxStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("214")).Padding(0, 1)
	replBoldStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Bold(true)
	replCodeStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("81"))
	replThinkSumStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Italic(true)
)

func indentStyledLines(style lipgloss.Style, text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = "  " + style.Render(line)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) styleLine(style, text string) string {
	switch style {
	case "section":
		return replSecStyle.Render("• " + text)
	case "thinking":
		return indentStyledLines(replThinkStyle, text)
	case "thinking-summary":
		return replThinkSumStyle.Render(text)
	case "output":
		return new(markdownBlock).render(text)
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
		return replUserStyle.Render("❯ " + text)
	case "user":
		return indentStyledLines(replOutStyle, text)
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
	b.WriteString(m.titleBar())
	b.WriteString(strings.Repeat("\n", 1+m.headerGap()))
	if m.vp.Height > 0 {
		if len(m.histItems) == 0 && len(m.live) == 0 && !m.inConfirm() {
			b.WriteString(m.welcome())
		} else {
			b.WriteString(m.vp.View())
		}
		b.WriteByte('\n')
	}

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

	b.WriteString(m.footer())
	return b.String()
}
