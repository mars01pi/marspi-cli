package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
)

func TestShellFailureReachesModelAndBothTerminals(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}
	cfg := runConfig(t, func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Messages []struct {
				Role, Content string
				ID            string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		last := body.Messages[len(body.Messages)-1]
		if last.Role == "user" {
			fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"probe","type":"function","function":{"name":"bash","arguments":"{\"cmd\":\"printf 'test failed' >&2; exit 7\"}"}}]}}]}`)
			return
		}
		if last.Role != "tool" || last.ID != "probe" || last.Content != "exit code: 7\ntest failed" {
			t.Errorf("incorrect tool response sent to model: %+v", last)
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"reported failure"}}]}`)
	})
	app := NewApp(cfg)
	defer app.registry.Close()
	app.console.SetHooks(&ui.Hooks{Silent: true})
	session, err := app.openSession("")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	model := tui.New(t.Context(), session, tui.Workspace{})
	plain := ui.NewPrinter()
	var lines []ui.Event
	plain.SetHooks(&ui.Hooks{Silent: true, OnEvent: func(e ui.Event) { lines = append(lines, e) }})
	var end events.Event
	defer session.Subscribe(func(event events.Event) {
		if event.Type == agent.EventToolStart || event.Type == agent.EventToolEnd {
			ui.RenderAgentEvent(model.RenderEvent, event)
		}
		if event.Type == agent.EventToolEnd {
			end = event
			renderToolEndPlain(plain, event)
		}
	})()
	done, err := session.Submit(t.Context(), "verify")
	if err != nil {
		t.Fatal(err)
	}
	if outcome := <-done; outcome.Err != nil || outcome.Result.Content != "reported failure" {
		t.Fatalf("model could not continue after a failed tool: %+v", outcome)
	}
	if end.ToolCallID != "probe" || end.ToolOK || end.Status != "failed" || end.ExitCode == nil || *end.ExitCode != 7 {
		t.Fatalf("event=%+v", end)
	}
	if len(model.HistorySnapshot()) < 2 || model.HistorySnapshot()[0].Style != "tool-fail" || !strings.Contains(model.HistorySnapshot()[1].Text, "exit code: 7") {
		t.Fatalf("TUI=%+v", model.HistorySnapshot())
	}
	if len(lines) < 2 || lines[len(lines)-1].Kind != ui.EvError || !strings.Contains(lines[0].Text, "exit code: 7") {
		t.Fatalf("plain=%+v", lines)
	}
}
