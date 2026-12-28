package toolresult

import (
	"context"
	"testing"

	"github.com/mars/marspi-core/agent"
)

func TestFromEvent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		event   agent.Event
		taskErr error
		status  string
		code    int // -1 for absent
	}{
		{"success", agent.Event{ToolName: "bash", ToolOK: true, ToolResultLines: []string{"exit code: 0", "error: bash canceled"}}, nil, "completed", 0},
		{"nonzero exit", agent.Event{ToolName: "bash", ToolResultLines: []string{"exit code: 124", "error: bash timed out"}}, nil, "failed", 124},
		{"exit before cancellation", agent.Event{ToolName: "bash", ToolResultLines: []string{"exit code: 1"}}, context.Canceled, "failed", 1},
		{"own deadline", agent.Event{ToolName: "bash", ToolResultLines: []string{"error: bash timed out"}}, nil, "timeout", -1},
		{"canceled shell", agent.Event{ToolName: "bash", ToolResultLines: []string{"error: bash canceled"}}, nil, "canceled", -1},
		{"no shell", agent.Event{ToolName: "bash", ToolResultLines: []string{"error: bash: missing sh"}}, nil, "failed", -1},
		{"denial", agent.Event{ToolDenied: true}, nil, "denied", -1},
		{"cancel during approval", agent.Event{ToolDenied: true}, context.Canceled, "canceled", -1},
		{"parent timeout", agent.Event{ToolName: "read"}, context.DeadlineExceeded, "timeout", -1},
		{"unrelated tool", agent.Event{ToolName: "read", ToolResultLines: []string{"exit code: 5"}}, nil, "failed", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, code := FromEvent(tc.event, tc.taskErr)
			got := -1
			if code != nil {
				got = *code
			}
			if status != tc.status || got != tc.code {
				t.Fatalf("status=%q code=%d, want %q and %d", status, got, tc.status, tc.code)
			}
		})
	}
}
