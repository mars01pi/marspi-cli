package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
)

// Render approval details separately from history so a rejected change does
// not leave a copy of the file's contents in the conversation viewport.
func (m *Model) layoutConfirm() int {
	width := max(1, m.width-4)
	lines := strings.Split(m.confirmMsg, "\n")
	for i, line := range lines {
		style := replOutStyle
		switch {
		case i == 0:
			style = replBoldStyle
		case strings.HasPrefix(line, "+"):
			style = replOkStyle
		case strings.HasPrefix(line, "-"):
			style = replErrStyle
		case strings.HasPrefix(line, "@@"):
			style = replToolStyle
		}
		lines[i] = style.Render(ansi.Hardwrap(line, width, true))
	}
	m.confirmView.Width = width
	m.confirmView.SetContent(strings.Join(lines, "\n"))
	// Header, input, status, two border lines and title.
	m.confirmView.Height = min(m.confirmView.TotalLineCount(), max(1, m.height-8))
	m.confirmView.SetYOffset(m.confirmView.YOffset)
	return m.confirmView.Height + 3
}

func (m *Model) renderConfirmPanel() string {
	title := i18n.T("approval.title")
	v := m.confirmView
	if v.TotalLineCount() > v.Height {
		title += fmt.Sprintf(" · ↑↓ PgUp/PgDn · %d–%d/%d", v.YOffset+1, v.YOffset+v.Height, v.TotalLineCount())
	}
	title = replWarnStyle.Bold(true).Render(ansi.Truncate(title, v.Width, "…"))
	return replConfirmBoxStyle.Width(max(2, m.width-2)).Render(title + "\n" + v.View())
}

func (m *Model) confirmScroll(key tea.KeyType) bool {
	switch key {
	case tea.KeyUp:
		m.confirmView.ScrollUp(1)
	case tea.KeyDown:
		m.confirmView.ScrollDown(1)
	case tea.KeyPgUp:
		m.confirmView.PageUp()
	case tea.KeyPgDown:
		m.confirmView.PageDown()
	case tea.KeyHome:
		m.confirmView.GotoTop()
	case tea.KeyEnd:
		m.confirmView.GotoBottom()
	default:
		return false
	}
	return true
}

func (m *Model) resetConfirmView() {
	m.confirmView = viewport.New(1, 1)
}
