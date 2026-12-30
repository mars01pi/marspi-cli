package tui_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/llm"
)

func fileScreen(t *testing.T) (*tui.Model, *strings.Builder) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "internal"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"main.go": "ROOT_BODY", "internal/main.go": "NESTED_BODY", "internal/测试 file.md": "DOC_BODY", ".env": "HIDDEN_BODY",
		"notes @main.go file.md": "NOTES_BODY",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var sent strings.Builder
	model := llm.ModelFunc(func(_ context.Context, req llm.GenerateRequest, _ llm.StreamHandler) (llm.Response, error) {
		for _, msg := range req.Messages {
			if text, ok := msg["content"].(string); ok {
				sent.WriteString(text)
			}
		}
		return llm.Response{Content: "done", FinishReason: "stop"}, nil
	})
	s, err := runtime.New(runtime.Options{
		Config: &config.Config{ProjectRoot: dir, MaxContext: 100000},
		Host:   ui.NewPrinterWithStreams(strings.NewReader(""), io.Discard, io.Discard),
		Runner: &agent.Runner{Model: model},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	screen := tui.New(t.Context(), s, tui.Workspace{})
	screen.Update(tea.WindowSizeMsg{Width: 110, Height: 25})
	return screen, &sent
}

func deliver(t *testing.T, screen *tui.Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing search command")
	}
	msg := cmd()
	// Search is the first command. The other commands may block waiting
	// for a blink timer or an unrelated event.
	if batch, ok := msg.(tea.BatchMsg); ok {
		msg = batch[0]()
	}
	screen.Update(msg)
}

func sendInput(t *testing.T, screen *tui.Model) {
	t.Helper()
	_, done := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if done == nil {
		t.Fatal("prompt not submitted")
	}
	done()
	screen.Update(screen.ListenEvents()())
}

func TestFileSelection(t *testing.T) {
	screen, sent := fileScreen(t)
	_, load := screen.Update(typed("对比 @ma"))
	deliver(t, screen, load)
	if view := ansi.Strip(screen.View()); !strings.Contains(view, "› @main.go") || !strings.Contains(view, "@internal/main.go") || strings.Contains(view, ".env") {
		t.Fatalf("missing candidates:\n%s", view)
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyDown})
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	screen.Update(typed("和 @internal/测"))
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	if sent.Len() != 0 || len(screen.HistorySnapshot()) != 0 {
		t.Fatal("selection submitted the prompt")
	}
	sendInput(t, screen)
	text := sent.String()
	if !strings.Contains(text, `对比 @internal/main.go 和 @"internal/测试 file.md"`) || !strings.Contains(text, "NESTED_BODY") || !strings.Contains(text, "DOC_BODY") || strings.Contains(text, "ROOT_BODY") {
		t.Fatalf("request=%s", text)
	}
	if strings.Contains(screen.View(), "NESTED_BODY") {
		t.Fatal("attachment in visible history")
	}
}

func TestFileMentionsRequireSelection(t *testing.T) {
	for _, input := range []string{"ask name@main.go", "review @main.go", "see @internal/", "/help @main.go", "code @@main.go"} {
		screen, sent := fileScreen(t)
		_, load := screen.Update(typed(input))
		sendInput(t, screen)
		if strings.Contains(sent.String(), "_BODY") || !strings.Contains(sent.String(), input) {
			t.Fatalf("unexpected expansion: %s", sent)
		}
		if load != nil && input == "review @main.go" {
			deliver(t, screen, load)
			if strings.Contains(screen.View(), "@internal/main.go") {
				t.Fatal("late results reopened menu")
			}
		}
	}
}

func TestFileMentionEditAndDismiss(t *testing.T) {
	screen, sent := fileScreen(t)
	_, load := screen.Update(typed("review @"))
	screen.Update(typed("main.go"))
	deliver(t, screen, load)
	screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if view := screen.View(); strings.Contains(view, "Tab") || !strings.Contains(view, "review @main.go") {
		t.Fatalf("dismiss changed text: %s", view)
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	for range 2 {
		screen.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	screen.Update(typed("o"))
	sendInput(t, screen)
	if strings.Contains(sent.String(), "_BODY") || !strings.Contains(sent.String(), "review @main.go") {
		t.Fatalf("deleted selection still attached: %s", sent)
	}
}

func TestFileDismissDuringSearch(t *testing.T) {
	screen, sent := fileScreen(t)
	_, load := screen.Update(typed("review @ma"))
	screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	deliver(t, screen, load)
	screen.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	if view := screen.View(); strings.Contains(view, "Tab") || !strings.Contains(view, "review @ma") {
		t.Fatalf("late search after Esc: %s", view)
	}
	sendInput(t, screen)
	if strings.Contains(sent.String(), "_BODY") || !strings.Contains(sent.String(), "review @ma") {
		t.Fatalf("dismissed search attached a file: %s", sent)
	}
}

func TestFileMultilineAndDuplicates(t *testing.T) {
	screen, sent := fileScreen(t)
	screen.Update(typed("read"))
	screen.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
	_, load := screen.Update(typed("@MAIN"))
	deliver(t, screen, load)
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	screen.Update(typed("@main.go"))
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	sendInput(t, screen)
	if text := sent.String(); !strings.Contains(text, "read\n@main.go @main.go") || strings.Count(text, "ROOT_BODY") != 1 {
		t.Fatalf("unexpected multiline request: %s", text)
	}
}

func TestFileSearchResumesWhenIdle(t *testing.T) {
	screen, _ := fileScreen(t)
	screen.Update(typed("first"))
	_, done := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	screen.Update(typed("next @ma"))
	if view := screen.View(); strings.Contains(view, "Tab") || strings.Contains(view, "Searching") {
		t.Fatalf("search while running: %s", view)
	}
	done()
	_, load := screen.Update(screen.ListenEvents()())
	if !strings.Contains(screen.View(), "Searching") {
		t.Fatal("search did not start for draft after task finished")
	}
	deliver(t, screen, load)
	if !strings.Contains(screen.View(), "@main.go") {
		t.Fatal("missing search results on return to idle")
	}
}

func TestFilePastedTextAndApproval(t *testing.T) {
	screen, sent := fileScreen(t)
	paste := typed("example @main.go")
	paste.Paste = true
	_, load := screen.Update(paste)
	deliver(t, screen, load)
	sendInput(t, screen)
	if strings.Contains(sent.String(), "_BODY") || !strings.Contains(sent.String(), "example @main.go") {
		t.Fatalf("pasted text attached a file: %s", sent)
	}
	screen.RenderEvent(ui.Event{Kind: ui.EvConfirm, ApprovalID: 1, Text: "apply?"})
	screen.Update(typed("@"))
	if view := screen.View(); strings.Contains(view, "Tab") || strings.Contains(view, "Searching") {
		t.Fatalf("opened search during approval: %s", view)
	}
}

func TestFileMentionInsideQuotedPath(t *testing.T) {
	screen, sent := fileScreen(t)
	_, load := screen.Update(typed("read @notes"))
	deliver(t, screen, load)
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	screen.Update(typed("@main"))
	screen.Update(tea.KeyMsg{Type: tea.KeyTab})
	for range "@main.go " {
		screen.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	sendInput(t, screen)
	if text := sent.String(); !strings.Contains(text, "NOTES_BODY") || strings.Contains(text, "ROOT_BODY") {
		t.Fatalf("a filename retained a deleted attachment: %s", text)
	}
}
