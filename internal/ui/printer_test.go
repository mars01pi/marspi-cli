package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrinterUsesInjectedStreams(t *testing.T) {
	var output bytes.Buffer
	printer := NewPrinterWithIO(strings.NewReader("hello\ny\n"), &output)

	line, err := printer.ReadLine()
	if err != nil || line != "hello\n" {
		t.Fatalf("line=%q err=%v", line, err)
	}
	if !printer.PromptApply("apply change") {
		t.Fatal("injected confirmation was not accepted")
	}
	printer.Text("done")
	if !strings.Contains(output.String(), "apply change") || !strings.Contains(output.String(), "done") {
		t.Fatalf("injected output=%q", output.String())
	}
}
