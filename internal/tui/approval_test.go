package tui_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/llm"
	"github.com/mars/marspi-core/tool"
)

type approvalTool struct {
	tool.Base
	printer *ui.Printer
	calls   int
}

func (*approvalTool) Name() string                  { return "apply" }
func (*approvalTool) Description() string           { return "Apply a test change" }
func (a *approvalTool) Confirm(map[string]any) bool { return a.printer.PromptApply("Apply change?") }
func (a *approvalTool) Run(map[string]any) tool.Result {
	a.calls++
	return tool.OK("applied")
}

func typed(text string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}
}

type approvalScreen struct {
	*tui.Model
	session    *runtime.Session
	change     *approvalTool
	approvalID uint64
	toolStatus string
	taskStatus string
}

func newApprovalScreen(t *testing.T) *approvalScreen {
	t.Helper()
	printer := ui.NewPrinterWithStreams(strings.NewReader(""), io.Discard, io.Discard)
	change := &approvalTool{printer: printer}
	registry := tool.NewEmptyRegistry(printer)
	registry.Register(change)
	first := true
	model := llm.ModelFunc(func(context.Context, llm.GenerateRequest, llm.StreamHandler) (llm.Response, error) {
		if first {
			first = false
			return llm.Response{
				ToolCalls:    []llm.ToolCall{{ID: "one", Name: change.Name()}},
				FinishReason: "tool_calls",
			}, nil
		}
		return llm.Response{Content: "ready for more", FinishReason: "stop"}, nil
	})
	active, err := runtime.New(runtime.Options{
		Config: &config.Config{MaxContext: 100000},
		Host:   printer,
		Runner: &agent.Runner{Model: model, Registry: registry, MaxIter: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(active.Close)
	screen := &approvalScreen{Model: tui.New(t.Context(), active, tui.Workspace{}), session: active, change: change}
	screen.Update(tea.WindowSizeMsg{Width: 100, Height: 32})

	printer.SetHooks(&ui.Hooks{Silent: true, OnEvent: screen.Post, Confirm: func(message string) bool {
		return active.Confirm(message, func(id uint64, text string) {
			screen.approvalID = id
			screen.Post(ui.Event{Kind: ui.EvConfirm, ApprovalID: id, Text: text})
		})
	}})

	t.Cleanup(active.Subscribe(func(event events.Event) {
		switch event.Type {
		case agent.EventToolEnd:
			screen.toolStatus = event.Status
		case events.TaskEnd:
			screen.taskStatus = event.Status
		}
		ui.RenderAgentEvent(screen.Post, event)
	}))

	return screen
}

func (s *approvalScreen) submit(t *testing.T, input string) tea.Cmd {
	t.Helper()
	s.Update(typed(input))
	_, cmd := s.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("could not submit %q", input)
	}
	return cmd
}

func TestApprovalKeys(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		key                              tea.KeyMsg
		calls                            int
		toolStatus, taskStatus, feedback string
	}{
		{"allow", typed("Y"), 1, "completed", "completed", "Confirmed"},
		{"deny", typed("n"), 0, "denied", "completed", "Declined"},
		{"escape", tea.KeyMsg{Type: tea.KeyEsc}, 0, "denied", "completed", "Declined"},
		{"interrupt", tea.KeyMsg{Type: tea.KeyCtrlC}, 0, "canceled", "canceled", i18n.T("tool.canceled")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				screen := newApprovalScreen(t)
				finish := screen.submit(t, "change")
				// Let the runner reach the approval wait, then process the queued UI events.
				synctest.Wait()
				screen.Update(screen.ListenEvents()())
				if view := screen.View(); !strings.Contains(view, "Confirm action") || !strings.Contains(view, "Apply change?") {
					t.Fatalf("missing confirmation panel:\n%s", view)
				}
				screen.Update(tea.KeyMsg{Type: tea.KeyEnter})
				if !strings.Contains(screen.View(), "Type y or n") {
					t.Fatal("empty answer did not prompt again")
				}
				screen.Update(tc.key)
				if strings.Contains(screen.View(), "Confirm action") {
					t.Fatal("approval still pending after key press")
				}
				finish()
				screen.Update(screen.ListenEvents()())
				if screen.change.calls != tc.calls || screen.toolStatus != tc.toolStatus || screen.taskStatus != tc.taskStatus {
					t.Fatalf("calls=%d tool=%q task=%q", screen.change.calls, screen.toolStatus, screen.taskStatus)
				}
				if screen.approvalID == 0 || screen.session.Approve(screen.approvalID, true) {
					t.Fatal("missing or reusable approval ID")
				}
				view := screen.View()
				if !strings.Contains(view, tc.feedback) {
					t.Fatalf("incorrect feedback:\n%s", view)
				}
				if tc.taskStatus == "canceled" {
					if strings.Contains(view, "Declined") || strings.Contains(view, "Confirmed") || strings.Contains(view, "context canceled") {
						t.Fatalf("interruption reported as an answer or error:\n%s", view)
					}
					screen.submit(t, "continue")()
					screen.Update(screen.ListenEvents()())
					if screen.taskStatus != "completed" || !strings.Contains(screen.View(), "ready for more") {
						t.Fatal("could not continue after interrupt")
					}
				}
				quit := screen.submit(t, "/quit")
				if _, ok := quit().(tea.QuitMsg); !ok || screen.View() != "" {
					t.Fatal("failed to quit cleanly")
				}
			})
		})
	}
}
