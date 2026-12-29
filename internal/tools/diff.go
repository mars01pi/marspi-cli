package tools

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/aymanbagabas/go-udiff"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
)

const maxDiffBytes = 256 << 10

// Keep file names and file data on their own terminal lines. Escape controls,
// including carriage returns and bidirectional formatting characters.
func displayLine(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			out.WriteString("    ")
		case unicode.IsPrint(r):
			out.WriteRune(r)
		default:
			quoted := fmt.Sprintf("%q", r)
			out.WriteString(quoted[1 : len(quoted)-1])
		}
	}
	return out.String()
}

func (c fileChange) prompt(root, name string) string {
	path := c.path
	if absolute, err := filepath.Abs(path); err == nil {
		if rel, err := filepath.Rel(root, absolute); err == nil && filepath.IsLocal(rel) {
			path = rel
		}
	}
	action := "diff.edit"
	if name == "write" {
		action = "diff.overwrite"
		if c.create {
			action = "diff.create"
		}
	}
	title := fmt.Sprintf(i18n.T(action), displayLine(path))
	if !c.create && c.info.Size() > maxDiffBytes {
		return title + "\n" + fmt.Sprintf(i18n.T("diff.large"), c.info.Size(), len(c.after))
	}
	return title + "\n" + changeDiff(c.before, c.after)
}

func changeDiff(before, after string) string {
	const maxLines = 200
	switch {
	case before == after:
		return i18n.T("diff.unchanged")
	case len(before) > maxDiffBytes || len(after) > maxDiffBytes:
		return fmt.Sprintf(i18n.T("diff.large"), len(before), len(after))
	case !utf8.ValidString(before) || !utf8.ValidString(after) || strings.ContainsRune(before, 0) || strings.ContainsRune(after, 0):
		return fmt.Sprintf(i18n.T("diff.binary"), len(before), len(after))
	}
	diff, err := udiff.ToUnified("before", "after", before, udiff.Strings(before, after), 3)
	if err != nil {
		return i18n.T("diff.unavailable")
	}
	// The prompt already identifies the path. Keep the hunk coordinates.
	lines := strings.Split(strings.TrimSuffix(diff, "\n"), "\n")
	if len(lines) < 3 {
		return i18n.T("diff.unavailable")
	}
	lines = lines[2:]
	total := len(lines)
	lines = lines[:min(total, maxLines)]
	partial := total > maxLines
	for i, line := range lines {
		text := displayLine(line)
		lines[i] = ansi.Truncate(text, 500, "…")
		partial = partial || lines[i] != text
	}
	if total > maxLines {
		lines = append(lines, fmt.Sprintf(i18n.T("diff.omitted"), total-maxLines))
	}
	preview := strings.Join(lines, "\n")
	if partial {
		return i18n.T("diff.partial") + "\n" + preview
	}
	return preview
}
