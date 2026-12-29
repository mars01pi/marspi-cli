package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-core/console"
	"github.com/mars/marspi-core/tool"
)

func TestFileToolsExecuteThroughCoreRegistry(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(Options{Root: root, Host: console.Nop{}})
	path := filepath.Join(root, "notes.txt")

	content, meta := registry.ExecuteQuiet("write", map[string]any{
		"path": path, "content": "hello from CLI tools",
	})
	if !meta.Success || content == nil {
		t.Fatalf("write content=%v meta=%+v", content, meta)
	}

	content, meta = registry.ExecuteQuiet("read", map[string]any{"path": path})
	if !meta.Success || !strings.Contains(content.(string), "hello from CLI tools") {
		t.Fatalf("read content=%v meta=%+v", content, meta)
	}

	content, meta = registry.ExecuteQuiet("write", map[string]any{
		"path": filepath.Join(root, "..", "outside.txt"), "content": "blocked",
	})
	if meta.Success || !strings.Contains(content.(string), "outside project root") {
		t.Fatalf("outside write content=%v meta=%+v", content, meta)
	}
}

func TestCompletionToolEndsTurn(t *testing.T) {
	registry := NewRegistry(Options{})
	content, meta := registry.ExecuteQuiet("attempt_completion", map[string]any{"result": "done"})
	if !meta.Success || !meta.EndTurn || content != "done" {
		t.Fatalf("content=%v meta=%+v", content, meta)
	}
}

func TestFileToolsHonorCanceledExecution(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file.txt")
	if err := os.WriteFile(path, []byte("initial"), 0600); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(Options{Root: root, Host: console.Nop{}})
	defer r.Close()
	for _, name := range []string{"write", "edit"} {
		operation, _ := r.Get(name)
		args := map[string]any{"path": path, "old": "initial", "new": "modified", "content": "modified"}
		if !operation.Confirm(args) {
			t.Fatal("expected confirmation")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		contextual, ok := operation.(tool.ContextualTool)
		if !ok {
			t.Errorf("%s cannot check cancellation before writing", name)
			continue
		}
		if result := contextual.RunCtx(ctx, ExecutionMeta{}, args); result.Success {
			t.Fatalf("succeeded after cancellation: %s", name)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "initial" {
			t.Fatalf("file changed after cancellation: %q %v", data, err)
		}
	}
}
