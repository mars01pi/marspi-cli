package runtime

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/llm"
)

// ValidateModel has no context. It deterministically reproduces a caller
// returning a denial before it observes the task's cancellation.
type approvalModel struct {
	llm.ModelFunc
	validate func() error
}

func (m approvalModel) ValidateModel() error { return m.validate() }

func TestSessionApprovalOutcome(t *testing.T) {
	denied := errors.New("denied")
	for _, tc := range []struct {
		action  string
		wantErr error
		status  string
		reason  agent.StopReason
	}{
		{"close", context.Canceled, "canceled", agent.StopCanceled},
		{"cancel", context.Canceled, "canceled", agent.StopCanceled},
		{"parent", context.Canceled, "canceled", agent.StopCanceled},
		{"deadline", context.DeadlineExceeded, "timeout", agent.StopTimeout},
		{"deny", denied, "failed", agent.StopError},
	} {
		t.Run(tc.action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				requests := make(chan uint64, 1)
				var active *Session
				model := approvalModel{validate: func() error {
					if active.Confirm("apply?", func(id uint64, _ string) { requests <- id }) {
						t.Error("approval unexpectedly granted")
					}
					return denied
				}}
				var err error
				active, err = New(Options{
					Config: &config.Config{MaxContext: 100000},
					Host:   silentHost{},
					Runner: &agent.Runner{Model: model},
				})
				if err != nil {
					t.Fatal(err)
				}
				defer active.Close()
				var end events.Event
				defer active.Subscribe(func(e events.Event) {
					if e.Type == events.TaskEnd {
						end = e
					}
				})()
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				done, err := active.Submit(ctx, "run")
				if err != nil {
					t.Fatal(err)
				}
				id := receive(t, requests)
				switch tc.action {
				case "close":
					active.Close()
				case "cancel":
					if !active.Cancel() {
						t.Fatal("no active task")
					}
				case "parent":
					cancel()
				case "deadline":
					<-ctx.Done()
				case "deny":
					if !active.Approve(id, false) {
						t.Fatal("denial rejected")
					}
				}
				outcome := receive(t, done)
				if !errors.Is(outcome.Err, tc.wantErr) || outcome.Result.StopReason != tc.reason {
					t.Fatalf("outcome=%+v, want %v and %s", outcome, tc.wantErr, tc.reason)
				}
				if end.Status != tc.status || end.Result == nil || end.Result.StopReason != tc.reason || end.Text != tc.wantErr.Error() {
					t.Fatalf("task_end=%+v, want %s and %s", end, tc.status, tc.reason)
				}
				if active.Approve(id, true) {
					t.Fatal("late approval accepted")
				}
			})
		})
	}
}
