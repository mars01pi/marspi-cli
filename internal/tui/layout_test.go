package tui_test

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
)

func checkFrame(t *testing.T, m *tui.Model, width, height int) string {
	t.Helper()
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	view := ansi.Strip(m.View())
	if lines := strings.Count(view, "\n") + 1; lines != height {
		t.Fatalf("got %d lines, want %d:\n%s", lines, height, view)
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > width {
			t.Fatalf("line wider than %d: %q", width, line)
		}
	}
	return view
}

func TestWorkspaceFrame(t *testing.T) {
	i18n.SetLang("zh")
	defer i18n.SetLang("en")
	m := tui.New(t.Context(), nil, tui.Workspace{Root: "/projects/示例项目", Model: "example-model", Permission: "workspace-write"})
	for _, size := range [][2]int{{104, 25}, {52, 17}, {22, 10}, {34, 12}, {108, 30}} {
		view := checkFrame(t, m, size[0], size[1])
		if size[0] > 90 {
			for _, want := range []string{"示例项目", "example-model", "workspace-write", "命令", "引用文件", "发送"} {
				if !strings.Contains(view, want) {
					t.Fatalf("missing %q:\n%s", want, view)
				}
			}
		}
	}
	m.RenderEvent(ui.Event{Kind: ui.EvStatus, Text: "round 1 | 321 in / 51 out | ctx 12%"})
	view := checkFrame(t, m, 104, 22)
	if !strings.Contains(view, "ctx 12%") || !strings.Contains(view, "发送") {
		t.Fatal(view)
	}
}

func TestDraftAndResize(t *testing.T) {
	m := tui.New(t.Context(), nil, tui.Workspace{Root: "/projects/meteor"})
	if view := checkFrame(t, m, 80, 20); !strings.Contains(view, "/projects/meteor") {
		t.Errorf("missing full path:\n%s", view)
	}
	m.Update(typed("start " + strings.Repeat("任务", 18) + " end"))
	for _, width := range []int{38, 80, 26, 110} {
		view := checkFrame(t, m, width, 18)
		if !strings.Contains(view, "start") || !strings.Contains(view, "end") {
			t.Errorf("lost part of wrapped draft:\n%s", view)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
	m.Update(typed("second line"))
	if view := checkFrame(t, m, 38, 18); !strings.Contains(view, "start") || !strings.Contains(view, "second line") {
		t.Fatal(view)
	}
}

func TestToolPreviewsStayWithTheirCalls(t *testing.T) {
	m := completionScreen(t)
	for _, id := range []string{"alpha", "beta"} {
		m.RenderEvent(ui.Event{Kind: ui.EvToolStart, TurnID: id, ToolCallID: "same", Text: "› " + id + "  path.go", ToolName: "read"})
	}
	m.RenderEvent(ui.Event{Kind: ui.EvToolDone, TurnID: "beta", ToolCallID: "same", ToolStatus: "failed", ToolResultLines: []string{"error1", "error2", "error3", "error4"}})
	m.RenderEvent(ui.Event{Kind: ui.EvToolDone, TurnID: "alpha", ToolCallID: "same", ToolStatus: "completed", ToolResultLines: []string{"preview text", "another line"}})
	m.RenderEvent(ui.Event{Kind: ui.EvDone})
	view := ansi.Strip(m.View())
	if strings.Contains(view, "preview text") || strings.Contains(view, "error4") || !strings.Contains(view, "error1") {
		t.Fatal(view)
	}
	m.Update(typed("draft"))
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	view = ansi.Strip(m.View())
	idx := -1
	for _, want := range []string{"✓ alpha", "preview text", "✗ beta", "error4", "draft"} {
		next := strings.Index(view, want)
		if next <= idx {
			t.Fatalf("missing or misplaced %q:\n%s", want, view)
		}
		idx = next
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	if view := m.View(); strings.Contains(view, "preview text") || strings.Contains(view, "error4") || !strings.Contains(view, "draft") {
		t.Fatal(view)
	}
}

func TestMarkdownStreamAndHistory(t *testing.T) {
	text := "## Changes\n- Review **settings** in `main.go`\n> Rerun tests\n```go\n    s := `**literal**`\n# comment\n```\n**Finished**"
	stream := completionScreen(t)
	stream.RenderEvent(ui.Event{Kind: ui.EvStreamDelta, StreamID: "one", Style: "output", Title: "Output", Text: text})
	live := checkFrame(t, stream, 84, 24)
	for _, want := range []string{"Changes", "• Review settings in main.go", "│ Rerun tests", "go", "    s := `**literal**`", "# comment", "Finished"} {
		if !strings.Contains(live, want) {
			t.Fatalf("missing %q:\n%s", want, live)
		}
	}
	if strings.Contains(live, "```") || strings.Contains(live, "## Changes") || strings.Contains(live, "**Finished**") {
		t.Fatal(live)
	}
	stream.RenderEvent(ui.Event{Kind: ui.EvStreamEnd, StreamID: "one"})
	stream.RenderEvent(ui.Event{Kind: ui.EvDone})
	plain := completionScreen(t)
	plain.RenderEvent(ui.Event{Kind: ui.EvSection, Title: "Output"})
	for _, line := range strings.Split(text, "\n") {
		plain.RenderEvent(ui.Event{Kind: ui.EvLine, Style: "output", Text: line})
	}
	plain.RenderEvent(ui.Event{Kind: ui.EvDone})
	if live != ansi.Strip(stream.View()) || live != checkFrame(t, plain, 84, 24) {
		t.Fatal("Markdown changed between live and final output")
	}
}

func TestMarkdownReflow(t *testing.T) {
	m := completionScreen(t)
	m.RenderEvent(ui.Event{Kind: ui.EvLine, Style: "output", Text: "```sh"})
	m.RenderEvent(ui.Event{Kind: ui.EvLine, Style: "output", Text: "    start " + strings.Repeat("长行", 11) + " last"})
	m.RenderEvent(ui.Event{Kind: ui.EvSection, Title: "Output"})
	m.RenderEvent(ui.Event{Kind: ui.EvLine, Style: "output", Text: "**next**"})
	m.RenderEvent(ui.Event{Kind: ui.EvDone})
	for _, width := range []int{90, 28, 64} {
		view := checkFrame(t, m, width, 24)
		if !strings.Contains(view, "start") || !strings.Contains(view, "last") || strings.Contains(view, "**next**") {
			t.Fatalf("dropped content after resize:\n%s", view)
		}
	}
}

func TestDraftLongPaste(t *testing.T) {
	for _, draft := range []string{strings.Repeat("一段中文 ", 80), strings.Repeat("previous line\n", 10)} {
		m := completionScreen(t)
		checkFrame(t, m, 72, 18)
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(draft + "TAIL"), Paste: true})
		if view := ansi.Strip(m.View()); !strings.Contains(view, "TAIL") {
			t.Errorf("paste hides cursor:\n%s", view)
		}
		for _, width := range []int{32, 120, 54} {
			if view := checkFrame(t, m, width, 14); !strings.Contains(view, "TAIL") {
				t.Errorf("resize hides cursor:\n%s", view)
			}
		}
	}
}

func TestWorkspaceLabelsAndHints(t *testing.T) {
	t.Setenv("HOME", "/home/test")
	m := tui.New(t.Context(), nil, tui.Workspace{Root: "/home/test/work/cli", Model: "sample\nmodel", Permission: "workspace-write"})
	if view := checkFrame(t, m, 96, 28); !strings.Contains(view, "~/work/cli") || !strings.Contains(view, "sample model") {
		t.Fatal(view)
	}
	m.RenderEvent(ui.Event{Kind: ui.EvStatus, Text: "round 2 | 872 in / 142 out | ctx 0%"})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	for _, width := range []int{42, 80, 96, 160} {
		view := checkFrame(t, m, width, 20)
		footer := view[strings.LastIndex(view, "\n")+1:]
		if strings.Count(footer, "Ctrl+O") != 1 || !strings.Contains(footer, "Enter") || strings.Contains(footer, "…") {
			t.Errorf("incomplete or repeated hints at width %d: %q", width, footer)
		}
	}
}

func TestToolPreviewsDeniedAndEmpty(t *testing.T) {
	m := completionScreen(t)
	m.RenderEvent(ui.Event{Kind: ui.EvToolStart, ToolCallID: "1", Text: "› write"})
	m.RenderEvent(ui.Event{Kind: ui.EvToolStart, ToolCallID: "2", Text: "› read"})
	m.RenderEvent(ui.Event{Kind: ui.EvToolDone, ToolCallID: "1", ToolStatus: "denied"})
	m.RenderEvent(ui.Event{Kind: ui.EvToolDone, ToolCallID: "2", ToolStatus: "completed", ToolResultLines: []string{""}})
	m.RenderEvent(ui.Event{Kind: ui.EvDone})
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Denied by user · write") || !strings.Contains(view, "✓ read") || strings.Contains(view, "▸") {
		t.Fatalf("misleading tool status:\n%s", view)
	}
}

func TestDraftResizeWhileEditing(t *testing.T) {
	m := completionScreen(t)
	m.Update(typed(strings.Repeat("line ", 12) + "AB"))
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	checkFrame(t, m, 32, 14)
	m.Update(typed("!"))
	view := checkFrame(t, m, 96, 24)
	if !strings.Contains(view, "A!B") {
		t.Fatalf("cursor moved while resizing:\n%s", view)
	}
}
