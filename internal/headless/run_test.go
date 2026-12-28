package headless

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-core/agent"
)

func TestToolCompletionJSON(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		status string
		code   *int
	}{{"completed", &zero}, {"denied", nil}, {"timeout", nil}, {"canceled", nil}, {"failed", nil}} {
		event := events.Event{
			Event:  agent.Event{Type: agent.EventToolEnd, ToolResultLines: []string{"private output"}},
			Status: tc.status, ExitCode: tc.code,
		}
		item := project(event, usage{})
		data, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if item.Type != "tool.completed" || item.Status != tc.status || strings.Contains(string(data), "private output") {
			t.Fatalf("unexpected tool event: %s", data)
		}
		if tc.code == nil && strings.Contains(string(data), "exit_code") {
			t.Fatalf("unexpected exit code: %s", data)
		}
		if tc.code != nil && !strings.Contains(string(data), `"exit_code":0`) {
			t.Fatalf("dropped exit code zero: %s", data)
		}
	}
}
