package tui_test

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/ui"
)

func TestApprovalDiffScrollAndDismiss(t *testing.T) {
	screen, _ := fileScreen(t)
	screen.Update(tea.WindowSizeMsg{Width: 60, Height: 18})
	text := "Overwrite 测试 file.txt?\n@@ -1 +1 @@\n-  old value\n+  new value\n" + strings.Repeat(" context\n", 30) + "+end_of_preview"
	screen.RenderEvent(ui.Event{Kind: ui.EvConfirm, ApprovalID: 42, Text: text})
	view := ansi.Strip(screen.View())
	for _, want := range []string{"Overwrite 测试 file.txt?", "-  old value", "+  new value", "PgDn"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in\n%s", want, view)
		}
	}
	if strings.Contains(view, "+end_of_preview") || strings.Contains(view, "Enter = allow") {
		t.Fatal(view)
	}
	for _, item := range screen.HistorySnapshot() {
		if strings.Contains(item.Text, "old value") {
			t.Fatal("diff in history")
		}
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if strings.Contains(screen.View(), "old value") {
		t.Fatal("did not page down")
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(screen.View(), "+end_of_preview") {
		t.Fatal("cannot reach last change")
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyHome})
	screen.Update(tea.WindowSizeMsg{Width: 40, Height: 14})
	view = ansi.Strip(screen.View())
	if !strings.Contains(view, "old value") || strings.Count(view, "\n") >= 14 {
		t.Fatalf("resized view:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > 40 {
			t.Errorf("overflow: %q", line)
		}
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if strings.Contains(screen.View(), "old value") || strings.Contains(screen.View(), "Confirm action") {
		t.Fatal("preview still visible after Esc")
	}
}
