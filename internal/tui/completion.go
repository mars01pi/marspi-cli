package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/slash"
)

type commandMenu struct {
	prefix   string
	matches  []slash.Command
	selected int
	rows     int
}

// Only offer replacement of a whole command token with the cursor at its end.
func (m *Model) syncCommands() {
	if m.running || m.inConfirm() || m.ta.LineCount() != 1 {
		m.menu = commandMenu{}
		return
	}
	input := m.ta.Value()
	if !strings.HasPrefix(input, "/") || strings.Contains(input, " ") {
		m.menu = commandMenu{}
		return
	}
	info := m.ta.LineInfo()
	if info.StartColumn+info.ColumnOffset != utf8.RuneCountInString(input) {
		m.menu = commandMenu{}
		return
	}
	if input != m.menu.prefix {
		m.menu = commandMenu{prefix: input, matches: slash.Match(input)}
	}
}

func (m *Model) commandKey(key tea.KeyMsg) bool {
	if m.menu.rows == 0 || key.Alt {
		return false
	}
	n := len(m.menu.matches)
	switch key.Type {
	case tea.KeyUp:
		m.menu.selected = (m.menu.selected + n - 1) % n
	case tea.KeyDown:
		m.menu.selected = (m.menu.selected + 1) % n
	case tea.KeyTab, tea.KeyEsc:
		if key.Type == tea.KeyTab {
			command := m.menu.matches[m.menu.selected]
			value := command.Name
			if command.TakesArgs {
				value += " "
			}
			m.ta.SetValue(value)
		}
		// Suppress this exact prefix until the next edit, even across resizes.
		m.menu = commandMenu{prefix: m.ta.Value()}
		m.adjustInputHeight()
	default:
		return false
	}
	return true
}

func (m commandMenu) render(width int) string {
	start := max(0, m.selected-m.rows+1)
	var b strings.Builder
	for i := start; i < start+m.rows; i++ {
		cmd := m.matches[i]
		marker, style := "  ", replDimStyle
		if i == m.selected {
			marker, style = "› ", replUserStyle
		}
		line := fmt.Sprintf("%s%-11s %-4s %s", marker, cmd.Name, cmd.Alias, cmd.Description())
		b.WriteString(style.Render(ansi.Truncate(line, width-1, "…")))
		b.WriteByte('\n')
	}
	return b.String()
}

func (m commandMenu) hint(width int) string {
	return ansi.Truncate(fmt.Sprintf("%d/%d  %s", m.selected+1, len(m.matches), i18n.T("cli.completion")), width-1, "…")
}
