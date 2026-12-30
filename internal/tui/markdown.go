package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/mars/marspi-cli/internal/ui"
)

// A renderer lives for one contiguous answer. Replaying it on each snapshot
// lets an unfinished fence be completed or discarded by the next delta.
type markdownBlock struct {
	fence string
}

func (md *markdownBlock) render(text string) string {
	lines := strings.Split(ansi.Strip(text), "\n")
	for i, line := range lines {
		lines[i] = md.renderLine(strings.TrimSuffix(line, "\r"))
	}
	return strings.Join(lines, "\n")
}

func (md *markdownBlock) renderLine(line string) string {
	trim := strings.TrimSpace(line)
	if md.fence != "" {
		if len(trim) >= len(md.fence) && strings.Trim(trim, md.fence[:1]) == "" {
			md.fence = ""
			return replDimStyle.Render("  ╰─")
		}
		return replDimStyle.Render("  │ ") + replCodeStyle.Render(line)
	}
	if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
		label := strings.TrimLeft(trim, trim[:1])
		md.fence = trim[:len(trim)-len(label)]
		return replDimStyle.Render("  ╭─ ") + replToolStyle.Render(strings.TrimSpace(label))
	}
	if title := strings.TrimLeft(line, "#"); len(title) < len(line) && len(line)-len(title) <= 6 && strings.HasPrefix(title, " ") {
		return "  " + ui.RenderInlineMarkdown(strings.TrimSpace(title), replBoldStyle, accentStyle, replCodeStyle)
	}
	prefix := "  "
	rest := strings.TrimLeft(line, " ")
	switch {
	case strings.HasPrefix(rest, "> "):
		prefix += replDimStyle.Render("│ ")
		line = rest[2:]
	case strings.HasPrefix(rest, "- ") || strings.HasPrefix(rest, "* ") || strings.HasPrefix(rest, "+ "):
		prefix += line[:len(line)-len(rest)] + accentStyle.Render("• ")
		line = rest[2:]
	}
	return prefix + ui.RenderInlineMarkdown(line, replOutStyle, replBoldStyle, replCodeStyle)
}
