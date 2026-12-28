package tui

import (
	"context"
	"testing"
	"time"

	"github.com/mars/marspi-cli/internal/ui"
)

func TestReplShutdownUnblocksEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	model := &Model{ctx: ctx, eventCh: make(chan ui.Event)}
	sent := make(chan struct{})
	go func() { model.Post(ui.Event{}); close(sent) }()
	cancel()
	select {
	case <-sent:
	case <-time.After(time.Second):
		t.Fatal("blocked sender after exit")
	}
	if msg := model.ListenEvents()(); msg != nil {
		t.Fatalf("event after shutdown: %v", msg)
	}
}
