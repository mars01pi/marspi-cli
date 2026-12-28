package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
)

func TestConsoleSinkUsesInjectedOutputStreams(t *testing.T) {
	var output, diagnostics bytes.Buffer
	printer := ui.NewPrinterWithStreams(strings.NewReader(""), &output, &diagnostics)
	sink := ConsoleSink(printer)

	sink(events.Event{Event: agent.Event{Type: agent.EventMessageStart}, MessageID: "message"})
	sink(events.Event{
		Event:     agent.Event{Type: agent.EventMessageDelta, DeltaField: agent.DeltaContent},
		MessageID: "message", Fragment: "answer",
	})
	sink(events.Event{Event: agent.Event{Type: agent.EventError, Text: "failed\ntry again"}})

	if !strings.Contains(output.String(), "answer") || !strings.Contains(output.String(), "failed") {
		t.Fatalf("output=%q", output.String())
	}
	if !strings.Contains(diagnostics.String(), "failed") || !strings.Contains(diagnostics.String(), "try again") {
		t.Fatalf("diagnostics=%q", diagnostics.String())
	}
}
