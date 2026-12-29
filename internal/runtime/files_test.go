package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/llm"
)

func TestSelectedFilesAreTaskLocal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("ONLY_IN_ATTACHMENT"), 0600); err != nil {
		t.Fatal(err)
	}
	var requests []string
	model := llm.ModelFunc(func(_ context.Context, req llm.GenerateRequest, _ llm.StreamHandler) (llm.Response, error) {
		var input strings.Builder
		for _, m := range req.Messages {
			if s, ok := m["content"].(string); ok {
				input.WriteString(s)
			}
		}
		requests = append(requests, input.String())
		if len(requests) == 1 {
			return llm.Response{}, errors.New("model offline")
		}
		return llm.Response{Content: "ok", FinishReason: "stop"}, nil
	})
	s, err := New(Options{
		Config: &config.Config{ProjectRoot: root, MaxContext: 100000, Permission: "read-only"},
		Host:   silentHost{}, Runner: &agent.Runner{Model: model}, Path: path,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	files, err := s.ProjectFiles(t.Context())
	if err != nil || !slices.Equal(files, []string{"main.go"}) {
		t.Fatalf("files=%q err=%v", files, err)
	}
	for i := range 2 {
		done, err := s.SubmitWithFiles(t.Context(), "review @main.go", []string{"main.go", "main.go"})
		if err != nil {
			t.Fatal(err)
		}
		outcome := receive(t, done)
		if (outcome.Err != nil) != (i == 0) {
			t.Fatalf("unexpected outcome: %+v", outcome)
		}
		if len(requests) != 2*i+1 || strings.Count(requests[2*i], "ONLY_IN_ATTACHMENT") != 1 || !strings.Contains(requests[2*i], "review @main.go") {
			t.Fatalf("requests=%q", requests)
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "ONLY_IN_ATTACHMENT") || !strings.Contains(string(data), "review @main.go") {
			t.Fatalf("saved messages=%s err=%v", data, err)
		}
		next, err := s.Submit(t.Context(), "@main.go")
		if err != nil {
			t.Fatal(err)
		}
		if o := receive(t, next); o.Err != nil {
			t.Fatal(o.Err)
		}
		if strings.Contains(requests[len(requests)-1], "ONLY_IN_ATTACHMENT") {
			t.Fatal("attachment leaked to next task")
		}
	}
	done, err := s.SubmitWithFiles(t.Context(), "review @missing", []string{"missing"})
	if err != nil {
		t.Fatal(err)
	}
	if o := receive(t, done); o.Err == nil || len(requests) != 4 {
		t.Fatalf("missing file reached model: %+v", o)
	}
	done, err = s.SubmitPrompt(t.Context(), "run @main.go")
	if err != nil {
		t.Fatal(err)
	}
	if o := receive(t, done); o.Err != nil || !strings.Contains(requests[4], "run @main.go") || strings.Contains(requests[4], "ONLY_IN_ATTACHMENT") {
		t.Fatalf("headless literal input: %+v", o)
	}
}
