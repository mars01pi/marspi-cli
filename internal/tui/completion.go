package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/slash"
)

type suggestion struct{ label, value string }

type completionMenu struct {
	prefix   string
	matches  []suggestion
	selected int
	rows     int
	files    bool
	notice   string
}

// Only replace tokens at the end of the draft. In particular, never replace
// the rest of a line when editing in the middle of a prompt.
func (m *Model) completionPrefix(input string) string {
	if m.running || m.inConfirm() || m.ta.Line() != m.ta.LineCount()-1 {
		return ""
	}
	line := input[strings.LastIndexByte(input, '\n')+1:]
	info := m.ta.LineInfo()
	if info.StartColumn+info.ColumnOffset != utf8.RuneCountInString(line) {
		return ""
	}
	if strings.HasPrefix(strings.TrimSpace(input), "/") {
		if m.ta.LineCount() == 1 && !strings.Contains(input, " ") {
			return input
		}
		return ""
	}
	if i := strings.LastIndexFunc(line, unicode.IsSpace); i >= 0 {
		_, size := utf8.DecodeRuneInString(line[i:])
		line = line[i+size:]
	}
	if m.session != nil && strings.HasPrefix(line, "@") && !strings.HasPrefix(line, "@@") {
		return line
	}
	return ""
}

func (m *Model) syncCompletions() {
	input := m.ta.Value()
	m.retainFiles(input)
	prefix := m.completionPrefix(input)
	if prefix == m.menu.prefix {
		return
	}
	m.menu = completionMenu{prefix: prefix}
	if strings.HasPrefix(prefix, "@") {
		m.menu.suggestFiles(m.index)
		return
	}
	for _, cmd := range slash.Match(prefix) {
		value := cmd.Name
		if cmd.TakesArgs {
			value += " "
		}
		label := fmt.Sprintf("%-11s %-4s %s", cmd.Name, cmd.Alias, cmd.Description())
		m.menu.matches = append(m.menu.matches, suggestion{label: label, value: value})
	}
}

func (m *Model) completionKey(key tea.KeyMsg) bool {
	if key.Alt {
		return false
	}
	if m.menu.notice != "" && key.Type == tea.KeyEsc {
		m.menu = completionMenu{prefix: m.menu.prefix}
		return true
	}
	if m.menu.rows == 0 {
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
			value := m.menu.matches[m.menu.selected].value
			if m.menu.files {
				if !slices.Contains(m.selectedFiles, value) {
					m.selectedFiles = append(m.selectedFiles, value)
				}
				value = fileToken(value) + " "
			}
			m.ta.SetValue(strings.TrimSuffix(m.ta.Value(), m.menu.prefix) + value)
		}
		m.menu = completionMenu{prefix: m.completionPrefix(m.ta.Value())}
		m.adjustInputHeight()
	default:
		return false
	}
	return true
}

func (m completionMenu) render(width int) string {
	start := max(0, m.selected-m.rows+1)
	var b strings.Builder
	for i := start; i < start+m.rows; i++ {
		marker, style := "  ", replDimStyle
		if i == m.selected {
			marker, style = "› ", replUserStyle
		}
		line := marker + m.matches[i].label
		b.WriteString(style.Render(ansi.Truncate(line, width-1, "…")))
		b.WriteByte('\n')
	}
	return b.String()
}

func (m completionMenu) hint(width int) string {
	key := "cli.completion"
	if m.files {
		key = "files.completion"
	}
	return ansi.Truncate(fmt.Sprintf("%d/%d  %s", m.selected+1, len(m.matches), i18n.T(key)), width-1, "…")
}
