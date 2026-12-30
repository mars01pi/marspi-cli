package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/i18n"
)

// Workspace contains display metadata only. The CLI owns configuration and
// permission decisions, including fallback to legacy mode.
type Workspace struct {
	Root, Model, Permission string
	Debug                   bool
}

func singleLine(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text))
}

func (w Workspace) forDisplay() Workspace {
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(home, w.Root); err == nil && filepath.IsLocal(rel) {
			w.Root = filepath.Join("~", rel)
		}
	}
	w.Root = singleLine(w.Root)
	w.Model = singleLine(w.Model)
	return w
}

func (m *Model) headerGap() int {
	if m.height >= 16 && !m.inConfirm() {
		return 1
	}
	return 0
}

// row keeps the right hand label intact, then truncates the left on cells,
// not bytes. Callers decide when to omit lower priority information.
func row(width int, left, right string) string {
	remaining := width - ansi.StringWidth(right)
	if remaining < 4 || right == "" {
		return ansi.Truncate(left, width, "…")
	}
	left = ansi.Truncate(left, remaining-2, "…")
	return left + strings.Repeat(" ", remaining-ansi.StringWidth(left)) + right
}

func (m *Model) titleBar() string {
	w := m.workspace
	width := max(1, m.width-2)
	brand := accentStyle.Render("◆ Marspi Cli")
	if width >= 62 {
		brand += replDimStyle.Render("  v" + config.Version)
	}
	if w.Debug {
		brand += replWarnStyle.Render("  debug")
	}
	if width >= 45 && w.Root != "" {
		brand += replDimStyle.Render("  /  ") + replBoldStyle.Render(filepath.Base(w.Root))
	}
	mode := replToolStyle.Render(w.Permission)
	if w.Permission == "full-access" {
		mode = replWarnStyle.Render(w.Permission)
	}
	if width >= 58 && w.Model != "" {
		limit := max(10, width/2-ansi.StringWidth(mode)-3)
		mode = replOutStyle.Render(ansi.Truncate(w.Model, limit, "…")) + replDimStyle.Render(" · ") + mode
	}
	return " " + row(width, brand, mode)
}

// The wordmark uses half blocks so it stays legible with ANSI colors disabled.
var wordmark = []string{
	"█▄  ▄█  ▄███▄  ████▄  ▄████  ████▄  ███",
	"█ ▀▀ █  █   █  █▄▄▄▀  ▀▄▄▄   █▄▄▄▀   █ ",
	"█    █  █▀▀▀█  █  █     ▀▀█  █       █ ",
	"▀    ▀  ▀   ▀  ▀   ▀  ▀▀▀▀   ▀      ▀▀▀",
}

func (m *Model) welcome() string {
	width, height := m.vp.Width, m.vp.Height
	var lines []string
	if width >= 44 && height >= 12 {
		for i, line := range wordmark {
			color := []string{"223", "216", "209", "203"}[i]
			lines = append(lines, lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(line))
		}
		lines = append(lines, "")
	}
	if root := m.workspace.Root; root != "" && height >= 6 {
		if overflow := ansi.StringWidth(root) - min(width, 60); overflow > 0 {
			root = ansi.TruncateLeft(root, overflow+1, "…")
		}
		lines = append(lines, replDimStyle.Render(root), "")
	}
	if height >= 4 && width >= 24 {
		keys := []string{"/", "@", "Ctrl+J"}
		actions := []string{i18n.T("tui.commands"), i18n.T("tui.files"), i18n.T("tui.newline")}
		col := 0
		for _, action := range actions {
			col = max(col, ansi.StringWidth(action))
		}
		for i, key := range keys {
			lines = append(lines, replToolStyle.Render(fmt.Sprintf("%-8s", key))+replOutStyle.Width(min(width-8, col)).Render(actions[i]))
		}
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Center, lines...))
}

func (m *Model) keyHints(width int) string {
	tools := "tui.tools"
	if m.showTools {
		tools = "tui.collapse"
	}
	hints := i18n.T("tui.send")
	for _, key := range []string{tools, "tui.slash", "tui.attach", "tui.think"} {
		next := hints + "   " + i18n.T(key)
		if ansi.StringWidth(next) <= width {
			hints = next
		}
	}
	return hints
}

func (m *Model) footer() string {
	width := max(1, m.width-2)
	left, right := m.statusBar, ""
	switch {
	case m.inConfirm():
	case m.menu.rows > 0:
		left = m.menu.hint(m.width)
	case m.menu.notice != "":
		left = m.menu.notice
	case len(m.selectedFiles) > 0:
		left = fmt.Sprintf(i18n.T("files.attached"), len(m.selectedFiles))
	case m.running:
		left = i18n.T("tui.stop")
		if m.spinText != "" {
			frame := replSpinnerFrames[m.spinIdx%len(replSpinnerFrames)]
			left = replSpinStyle.Render(frame) + " " + singleLine(m.spinText)
			if width > 28 {
				right = i18n.T("tui.stop")
			}
		}
	case !m.autoScroll && !m.vp.AtBottom():
		left = i18n.T("tui.scrolled")
		right = fmt.Sprintf("%.0f%%", m.vp.ScrollPercent()*100)
	default:
		available := width
		if m.usage != "" && width >= ansi.StringWidth(m.usage)+32 {
			right = m.usage
			available -= ansi.StringWidth(right) + 2
		}
		if left == "" {
			left = m.keyHints(available)
		}
	}
	return " " + row(width, replDimStyle.Render(left), replToolStyle.Render(right))
}
