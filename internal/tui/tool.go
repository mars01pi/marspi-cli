package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
)

// Only the existing tool event preview is available here. Expanding never
// re-runs the tool or reads a file from the UI.
func (m *Model) renderTool(item HistoryItem, preview string) string {
	lines := strings.Split(preview, "\n")
	header := m.styleLine(item.Style, item.Text)
	if !m.showTools && item.Style == "tool-ok" {
		return header + replDimStyle.Render("  ▸ "+fmt.Sprintf(i18n.T("tui.preview"), len(lines)))
	}
	if !m.showTools && len(lines) > replToolFailPreview {
		more := fmt.Sprintf(i18n.T("tui.more"), len(lines)-replToolFailPreview)
		lines = append(lines[:replToolFailPreview], "… "+more)
	}
	var b strings.Builder
	b.WriteString(header)
	for i, line := range lines {
		prefix := "  │ "
		if i == len(lines)-1 {
			prefix = "  ╰ "
		}
		b.WriteByte('\n')
		b.WriteString(replDimStyle.Render(prefix + ansi.Strip(line)))
	}
	return b.String()
}
