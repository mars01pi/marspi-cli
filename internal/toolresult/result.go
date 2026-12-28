// Package toolresult maps Core tool completions to the CLI's public statuses.
package toolresult

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mars/marspi-core/agent"
)

const (
	Completed = "completed"
	Failed    = "failed"
	Denied    = "denied"
	Canceled  = "canceled"
	Timeout   = "timeout"
)

// Core forwards the tool's content to the model, but only its preview to
// subscribers. Bash reserves the first line for this header, before stdout
// and stderr. Never infer an outcome from the command's own output.
const (
	BashExitPrefix = "exit code: "
	BashCanceled   = "error: bash canceled"
	BashTimeout    = "error: bash timed out"
)

// FromEvent resolves the tool outcome independently of the final task result.
// A recorded shell exit wins over cancellation that arrived after the exit.
func FromEvent(ev agent.Event, taskErr error) (status string, exitCode *int) {
	status = Failed
	if ev.ToolOK {
		status = Completed
	}
	if ev.ToolName == "bash" && !ev.ToolDenied && len(ev.ToolResultLines) > 0 {
		header := ev.ToolResultLines[0]
		if !ev.ToolOK {
			switch header {
			case BashTimeout:
				return Timeout, nil
			case BashCanceled:
				return Canceled, nil
			}
		}
		if value, ok := strings.CutPrefix(header, BashExitPrefix); ok {
			code, err := strconv.Atoi(value)
			if err == nil && code >= 0 && (code == 0) == ev.ToolOK {
				return status, &code
			}
		}
	}
	// A canceled approval also returns false from Confirm. The task context
	// distinguishes that path from the user explicitly answering "no".
	if !ev.ToolOK {
		switch {
		case errors.Is(taskErr, context.DeadlineExceeded):
			return Timeout, nil
		case errors.Is(taskErr, context.Canceled):
			return Canceled, nil
		case ev.ToolDenied:
			return Denied, nil
		}
	}
	return status, nil
}
