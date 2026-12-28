package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/console"
	"github.com/mars/marspi-core/llm"
)

type silentHost struct{ console.Nop }

func (silentHost) Success(string) {}

func newTestSession(t *testing.T, model llm.Model) *Session {
	t.Helper()
	active, err := New(Options{
		Config: &config.Config{MaxContext: 100000}, Host: silentHost{}, Runner: &agent.Runner{Model: model},
		Path: filepath.Join(t.TempDir(), "session.json"), SystemPrompt: "rules",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(active.Close)
	return active
}

func receive[Value any](t *testing.T, channel <-chan Value) Value {
	t.Helper()
	select {
	case value := <-channel:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for runtime")
	}
	panic("unreachable")
}

func TestSessionBusyCancellationAndReuse(t *testing.T) {
	started := make(chan struct{})
	active := newTestSession(t, llm.ModelFunc(func(ctx context.Context, req llm.GenerateRequest, stream llm.StreamHandler) (llm.Response, error) {
		close(started)
		<-ctx.Done()
		return llm.Response{}, ctx.Err()
	}))
	done, err := active.Submit(t.Context(), "/compact")
	if err != nil {
		t.Fatal(err)
	}
	receive(t, started)
	if _, err := active.Submit(t.Context(), "/new"); !errors.Is(err, ErrBusy) {
		t.Fatalf("parallel submit: %v", err)
	}
	if !active.Cancel() {
		t.Fatal("cancel did not find task")
	}
	if outcome := receive(t, done); !errors.Is(outcome.Err, context.Canceled) || active.history.Len() != 1 {
		t.Fatalf("cancelled compact: %+v history=%v", outcome, active.history.Messages)
	}
	done, err = active.Submit(t.Context(), "/new")
	if err != nil {
		t.Fatal(err)
	}
	if outcome := receive(t, done); outcome.Err != nil {
		t.Fatal(outcome.Err)
	}
	active.Close()
	if _, err := active.Submit(t.Context(), "after close"); !errors.Is(err, ErrClosed) {
		t.Fatalf("submit after close: %v", err)
	}
}

func TestSessionHoldsFileLockUntilClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	options := Options{
		Config: &config.Config{MaxContext: 100000}, Host: silentHost{},
		Runner: &agent.Runner{Model: llm.ModelFunc(func(context.Context, llm.GenerateRequest, llm.StreamHandler) (llm.Response, error) {
			return llm.Response{Content: "ok", FinishReason: "stop"}, nil
		})},
		Path: path, SystemPrompt: "rules",
	}
	first, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(options); !errors.Is(err, session.ErrLocked) {
		t.Fatalf("second session error=%v, want ErrLocked", err)
	}
	first.Close()
	second, err := New(options)
	if err != nil {
		t.Fatalf("session after close: %v", err)
	}
	second.Close()
}

func TestSessionApprovalIsSingleUseAndCloseUnblocks(t *testing.T) {
	requests := make(chan uint64, 1)
	var active *Session
	active = newTestSession(t, llm.ModelFunc(func(ctx context.Context, req llm.GenerateRequest, stream llm.StreamHandler) (llm.Response, error) {
		allowed := active.Confirm("apply?", func(id uint64, _ string) { requests <- id })
		if !allowed {
			return llm.Response{}, errors.New("denied")
		}
		return llm.Response{Content: "done", FinishReason: "stop"}, nil
	}))
	first, err := active.Submit(t.Context(), "first")
	if err != nil {
		t.Fatal(err)
	}
	id := receive(t, requests)
	if active.Approve(id+1, true) || !active.Approve(id, true) || active.Approve(id, true) {
		t.Fatal("wrong approval accepted")
	}
	if outcome := receive(t, first); outcome.Err != nil || outcome.Result.Content != "done" {
		t.Fatalf("outcome=%+v", outcome)
	}
	second, err := active.Submit(t.Context(), "second")
	if err != nil {
		t.Fatal(err)
	}
	next := receive(t, requests)
	if next == id || active.Approve(id, true) {
		t.Fatal("stale approval accepted")
	}
	closed := make(chan struct{})
	go func() { active.Close(); close(closed) }()
	receive(t, closed)
	if outcome := receive(t, second); !errors.Is(outcome.Err, context.Canceled) || active.Approve(next, true) {
		t.Fatalf("after close: %+v", outcome)
	}
}

func TestCommandErrorsReachCaller(t *testing.T) {
	active := newTestSession(t, nil)
	for _, input := range []string{"/loop", "/lg", "/df --workflow", "/supervise resume"} {
		done, err := active.Submit(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		if outcome := receive(t, done); outcome.Err == nil || active.history.Len() != 1 {
			t.Fatalf("command %q: %+v", input, outcome)
		}
	}
}
