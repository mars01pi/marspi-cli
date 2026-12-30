package tui_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/llm"
)

func completionScreen(t *testing.T) *tui.Model {
	t.Helper()
	m := tui.New(t.Context(), nil, tui.Workspace{})
	m.Update(tea.WindowSizeMsg{Width: 96, Height: 24})
	return m
}

func commandScreen(t *testing.T, model llm.Model) *tui.Model {
	t.Helper()
	printer := ui.NewPrinterWithStreams(strings.NewReader(""), io.Discard, io.Discard)
	session, err := runtime.New(runtime.Options{
		Config: &config.Config{MaxContext: 100000}, Host: printer, Runner: &agent.Runner{Model: model},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	screen := tui.New(t.Context(), session, tui.Workspace{})
	screen.Update(tea.WindowSizeMsg{Width: 96, Height: 24})
	printer.SetHooks(&ui.Hooks{Silent: true, OnEvent: screen.Post})
	return screen
}

func TestCompleteHelpRequiresEnter(t *testing.T) {
	screen := commandScreen(t, nil)
	screen.Update(typed("/he"))
	if view := screen.View(); !strings.Contains(view, "/help") || !strings.Contains(view, "Tab") {
		t.Fatalf("missing suggestion:\n%s", view)
	}
	if _, cmd := screen.Update(tea.KeyMsg{Type: tea.KeyTab}); cmd != nil || len(screen.HistorySnapshot()) != 0 || strings.Contains(screen.View(), "Tab") {
		t.Fatal("Tab should only fill the input")
	}
	_, done := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if done == nil {
		t.Fatal("no submission")
	}
	done()
	screen.Update(screen.ListenEvents()())
	if view := screen.View(); !strings.Contains(view, "/s or /stop") || !strings.Contains(view, "/h or /help") {
		t.Fatalf("missing help:\n%s", view)
	}
}

func TestCompletionNavigation(t *testing.T) {
	for _, tc := range []struct {
		prefix       string
		keys         []tea.KeyType
		suffix, want string
	}{
		{"/l", nil, "goal", "/loop goal"},
		{"/l", []tea.KeyType{tea.KeyDown}, "goal", "/loopg goal"},
		{"/l", []tea.KeyType{tea.KeyUp}, "goal", "/loopg goal"},
		{"/df", nil, "list", "/devflow list"},
		{"/s", []tea.KeyType{tea.KeyDown}, "list", "/supervise list"},
		{"/", []tea.KeyType{tea.KeyUp}, "", "/quit"},
	} {
		screen := completionScreen(t)
		screen.Update(typed(tc.prefix))
		for _, key := range tc.keys {
			screen.Update(tea.KeyMsg{Type: key})
		}
		screen.Update(tea.KeyMsg{Type: tea.KeyTab})
		if tc.suffix != "" {
			screen.Update(typed(tc.suffix))
		}
		if view := ansi.Strip(screen.View()); !strings.Contains(view, tc.want) || strings.Contains(view, "Tab") {
			t.Errorf("want %q:\n%s", tc.want, view)
		}
	}
}

func TestCompletionDismissalAndFiltering(t *testing.T) {
	screen := completionScreen(t)
	screen.Update(typed("/l"))
	screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if view := screen.View(); strings.Contains(view, "Tab") || !strings.Contains(view, "/l") {
		t.Fatalf("Esc changed input:\n%s", view)
	}
	screen.Update(typed("g"))
	if !strings.Contains(screen.View(), "/loopg") {
		t.Fatal("editing should reopen suggestions")
	}
	screen.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if strings.Contains(screen.View(), "Tab") {
		t.Fatal("cursor inside a command")
	}
	for _, input := range []string{"text /he", "/unknown", "/tmp/test", "/df list", "/g", "/help\nmore"} {
		screen = completionScreen(t)
		screen.Update(typed(input))
		if strings.Contains(screen.View(), "Tab") {
			t.Errorf("unexpected completion for %q", input)
		}
	}
}

func TestCompletionKeepsEnterLiteral(t *testing.T) {
	screen := commandScreen(t, nil)
	screen.Update(typed("/s"))
	screen.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, done := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if done == nil {
		t.Fatal("missing submission")
	}
	done()
	screen.Update(screen.ListenEvents()())
	if !strings.Contains(screen.View(), "No task running.") {
		t.Fatal("Enter should submit /s, ignoring highlighted /supervise")
	}
}

func TestCompletionDoesNotInterceptStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		screen := commandScreen(t, llm.ModelFunc(func(ctx context.Context, _ llm.GenerateRequest, _ llm.StreamHandler) (llm.Response, error) {
			<-ctx.Done()
			return llm.Response{}, ctx.Err()
		}))
		screen.Update(typed("wait"))
		_, done := screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if done == nil {
			t.Fatal("task not submitted")
		}
		synctest.Wait()
		screen.Update(typed("/s"))
		if strings.Contains(screen.View(), "Tab") {
			t.Fatal("suggestions while running")
		}
		screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
		done()
		screen.Update(screen.ListenEvents()())
		if !strings.Contains(screen.View(), "Stopping…") {
			t.Fatal("/s did not stop task")
		}
	})
}

func TestCompletionDoesNotInterceptApproval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		screen := newApprovalScreen(t)
		finish := screen.submit(t, "change")
		synctest.Wait()
		screen.Update(screen.ListenEvents()())
		screen.Update(typed("/"))
		if strings.Contains(screen.View(), "Tab") {
			t.Fatal("suggestions during approval")
		}
		screen.Update(tea.KeyMsg{Type: tea.KeyEsc})
		finish()
		if screen.toolStatus != "denied" || screen.change.calls != 0 {
			t.Fatal("Esc must deny approval")
		}
	})
}

func TestCompletionResizeAndLocalization(t *testing.T) {
	i18n.SetLang("zh")
	defer i18n.SetLang("en")
	screen := completionScreen(t)
	screen.Update(typed("/"))
	if !strings.Contains(screen.View(), "显示本帮助信息") {
		t.Fatal("missing translated command")
	}
	screen.Update(tea.WindowSizeMsg{Width: 30, Height: 13})
	screen.Update(tea.KeyMsg{Type: tea.KeyUp})
	view := ansi.Strip(screen.View())
	if !strings.Contains(view, "/quit") || strings.Count(view, "\n") >= 13 {
		t.Fatalf("selection outside viewport:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > 30 {
			t.Errorf("overflow: %q", line)
		}
	}
	screen.RenderEvent(ui.Event{Kind: ui.EvConfirm, ApprovalID: 1, Text: "apply?"})
	if strings.Contains(screen.View(), "/quit") {
		t.Fatal("approval should close suggestions")
	}
}
