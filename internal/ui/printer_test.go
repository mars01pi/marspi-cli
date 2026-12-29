package ui

import (
	"bytes"
	"context"
	"io"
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

func TestCanceledPromptRejectsBufferedApproval(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	printer := NewPrinterWithIO(strings.NewReader(""), io.Discard)
	printer.SetInput(ctx, strings.NewReader("task\ny\n"))
	if line, err := printer.ReadLine(); err != nil || line != "task\n" {
		t.Fatalf("line=%q err=%v", line, err)
	}
	cancel()
	if printer.PromptApply("apply change") {
		t.Fatal("canceled prompt accepted a buffered reply")
	}
}

func TestPlainDiffApproval(t *testing.T) {
	var output bytes.Buffer
	p := NewPrinterWithIO(strings.NewReader("\nn\n"), &output)
	if p.PromptApply("Overwrite README.md?\n@@ -1 +1 @@\n-old\n+new") {
		t.Fatal("empty answer approved")
	}
	text := stripANSI(output.String())
	if strings.Count(text, "@@") != 2 || !strings.Contains(text, "-old\n+new\n") || strings.Count(text, "[y/n]") != 2 {
		t.Fatalf("approval should display the preview once and ask again on empty input: %q", text)
	}
}
