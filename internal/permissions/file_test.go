package permissions_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/permissions"
	"github.com/mars/marspi-cli/internal/tools"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/console"
	"github.com/mars/marspi-core/tool"
)

func guardedFiles(t *testing.T, dir string, mode permissions.Mode, approve func(string) bool) *tool.Registry {
	t.Helper()
	host := console.Nop{}
	base := tools.NewRegistry(tools.Options{Root: dir, Host: host})
	t.Cleanup(func() { base.Close() })
	registry := permissions.WrapRegistry(base, host, permissions.Policy{Mode: mode, Root: dir, Approve: approve})
	t.Cleanup(func() { registry.Close() })
	return registry
}

func TestFileWriteApproval(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "配置 file.txt")
	if err := os.WriteFile(path, []byte("before\nkeep\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var prompt string
	registry := guardedFiles(t, root, permissions.WorkspaceWrite, func(text string) bool {
		prompt = text
		return false
	})
	_, meta := registry.ExecuteQuiet("write", map[string]any{"path": path, "content": "after\nkeep\n"})
	for _, want := range []string{"配置 file.txt", "@@", "-before", "+after", " keep"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing %q in approval %q", want, prompt)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "before\nkeep\n" || !meta.Denied {
		t.Fatalf("denied write %q %v %+v", data, err, meta)
	}
}

func TestFileChangeDuringApproval(t *testing.T) {
	for _, name := range []string{"create", "overwrite", "edit"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "file.txt")
			if name != "create" {
				if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			toolName := "write"
			args := map[string]any{"path": path, "content": "after"}
			if name == "edit" {
				toolName = "edit"
				args = map[string]any{"path": path, "old": "before", "new": "after"}
			}
			registry := guardedFiles(t, root, permissions.WorkspaceWrite, func(string) bool {
				if err := os.WriteFile(path, []byte("external before"), 0600); err != nil {
					t.Fatal(err)
				}
				return true
			})
			result, meta := registry.ExecuteQuiet(toolName, args)
			if data, err := os.ReadFile(path); err != nil || string(data) != "external before" {
				t.Fatalf("overwrote another change: %q %v", data, err)
			}
			if meta.Success || meta.Denied || !strings.Contains(result.(string), "changed during approval") {
				t.Fatalf("stale approval should report a conflict: %v %+v", result, meta)
			}
		})
	}
}

func TestFileReviewResults(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "example")
	var prompts []string
	r := guardedFiles(t, root, permissions.WorkspaceWrite, func(text string) bool { prompts = append(prompts, text); return true })
	run := func(name string, args map[string]any, expected string) string {
		t.Helper()
		args["path"] = path
		before := len(args)
		prompts = nil
		result, meta := r.ExecuteQuiet(name, args)
		if !meta.Success || len(prompts) != 1 || len(args) != before || strings.Contains(result.(string), "@@") {
			t.Fatalf("unexpected %s: %v %+v %q", name, result, meta, prompts)
		}
		if body, err := os.ReadFile(path); err != nil || string(body) != expected {
			t.Fatalf("file=%q err=%v", body, err)
		}
		return prompts[0]
	}
	body := "A=1\n" + strings.Repeat("same\n", 10) + "B=1\n"
	prompt := run("write", map[string]any{"content": body}, body)
	if !strings.Contains(prompt, "Create example?") || !strings.Contains(prompt, "+B=1") {
		t.Fatal(prompt)
	}
	prompts = nil
	result, meta := r.ExecuteQuiet("edit", map[string]any{"path": path, "old": "=1", "new": "=2"})
	if meta.Success || meta.Denied || len(prompts) != 0 || !strings.Contains(result.(string), "must be unique") {
		t.Fatalf("invalid edit: %v %+v", result, meta)
	}
	body = "A=2\n" + strings.Repeat("same\n", 10) + "B=2\n"
	prompt = run("edit", map[string]any{"old": "=1", "new": "=2", "all": true}, body)
	for _, want := range []string{"Edit example?", "-A=1\n+A=2", "-B=1\n+B=2", "@@ -9"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing %q: %s", want, prompt)
		}
	}
	prompt = run("edit", map[string]any{"old": "B=2\n", "new": ""}, strings.TrimSuffix(body, "B=2\n"))
	if !strings.Contains(prompt, "-B=2") {
		t.Fatal(prompt)
	}
}

func TestFileReviewBounds(t *testing.T) {
	root := t.TempDir()
	var prompt string
	r := guardedFiles(t, root, permissions.WorkspaceWrite, func(text string) bool { prompt = text; return false })
	for _, tc := range []struct{ body, want string }{
		{"a\x1b[2Jb\rc\u202e", "\\x1b[2Jb\\rc\\u202e"},
		{"a\x00b", "Binary file"},
		{strings.Repeat("a", 256<<10) + "b", "Large file"},
		{strings.Repeat("a\n", 300), "lines omitted"},
		{strings.Repeat("长", 501), "…"},
	} {
		prompt = ""
		_, meta := r.ExecuteQuiet("write", map[string]any{"path": filepath.Join(root, "file"), "content": tc.body})
		if (tc.want == "lines omitted" || tc.want == "…") && !strings.Contains(prompt, "Partial preview") {
			t.Error("missing partial preview warning")
		}
		if !meta.Denied || !strings.Contains(prompt, tc.want) || strings.ContainsAny(prompt, "\x00\x1b\r\u202e") || len(prompt) > 2000 {
			t.Fatalf("bad preview (size %d) for %q: %.200s", len(prompt), tc.want, prompt)
		}
	}
}

func TestFileReviewWhenParentChanges(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "original")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "new.txt")
	r := guardedFiles(t, root, permissions.WorkspaceWrite, func(string) bool {
		if err := os.Rename(dir, filepath.Join(root, "moved")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		return true
	})
	result, meta := r.ExecuteQuiet("write", map[string]any{"path": path, "content": "value"})
	if _, err := os.Stat(path); !os.IsNotExist(err) || meta.Success {
		t.Fatalf("wrote into replaced directory: %v %+v", result, meta)
	}
}

func TestFileReviewPermissionModes(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	path := filepath.Join(root, "inside.txt")
	for _, file := range []string{path, outside} {
		if err := os.WriteFile(file, []byte("local reference"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		mode    permissions.Mode
		name    string
		allowed bool
	}{
		{permissions.Legacy, "write", true},
		{permissions.ReadOnly, "write", false},
		{permissions.ReadOnly, "edit", false},
		{permissions.FullAccess, "write", true},
		{permissions.FullAccess, "edit", true},
	} {
		r := guardedFiles(t, root, tc.mode, func(string) bool { t.Error("unexpected approval"); return false })
		_, meta := r.ExecuteQuiet(tc.name, map[string]any{"path": path, "content": "local reference", "old": "local", "new": "next"})
		if meta.Success != tc.allowed || meta.Denied == tc.allowed {
			t.Errorf("%s %s: %+v", tc.mode, tc.name, meta)
		}
	}
	for _, mode := range []permissions.Mode{permissions.ReadOnly, permissions.WorkspaceWrite, permissions.FullAccess} {
		r := guardedFiles(t, root, mode, func(prompt string) bool {
			if mode != permissions.FullAccess || strings.Contains(prompt, "local reference") {
				t.Errorf("unexpected preview: %s", prompt)
			}
			return false
		})
		_, meta := r.ExecuteQuiet("write", map[string]any{"path": outside, "content": "blocked"})
		if !meta.Denied {
			t.Errorf("outside write: %+v", meta)
		}
	}
}

func TestFileLargeOverwriteChange(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "large.txt")
	before := strings.Repeat("a", 256<<10)
	if err := os.WriteFile(path, []byte(before+"b"), 0600); err != nil {
		t.Fatal(err)
	}
	r := guardedFiles(t, root, permissions.WorkspaceWrite, func(prompt string) bool {
		if !strings.Contains(prompt, "Large file") || !strings.Contains(prompt, "262145") || len(prompt) > 150 {
			t.Fatal(prompt)
		}
		if err := os.WriteFile(path, []byte(before+"c"), 0600); err != nil {
			t.Fatal(err)
		}
		return true
	})
	_, meta := r.ExecuteQuiet("write", map[string]any{"path": path, "content": "new"})
	if got, err := os.ReadFile(path); err != nil || string(got) != before+"c" || meta.Success || meta.Denied {
		t.Fatalf("lost same-sized external change: %v %+v", err, meta)
	}
}

func TestFileChangeApprovalLegacy(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "legacy.txt")
	if err := os.WriteFile(path, []byte("A=1\nlocal\nB=1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	host := ui.NewPrinterWithIO(strings.NewReader("n\n"), &output)
	base := tools.NewRegistry(tools.Options{Root: root, Host: host})
	defer base.Close()
	r := permissions.WrapRegistry(base, host, permissions.Policy{Mode: permissions.Legacy, Root: root})
	defer r.Close()
	_, meta := r.ExecuteQuiet("edit", map[string]any{"path": path, "old": "=1", "new": "=2", "all": true})
	for _, line := range []string{"-A=1", "+A=2", "-B=1", "+B=2", " local", "[y/n]"} {
		if strings.Count(output.String(), line) != 1 {
			t.Fatalf("missing or duplicated %q in %q", line, output.String())
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "A=1\nlocal\nB=1\n" || !meta.Denied {
		t.Fatalf("legacy denial %q %v %+v", data, err, meta)
	}
}

func TestFileReviewIsPerCall(t *testing.T) {
	root := t.TempDir()
	r := guardedFiles(t, root, permissions.WorkspaceWrite, func(string) bool { return true })
	write, _ := r.Get("write")
	first := map[string]any{"path": filepath.Join(root, "a"), "content": "original"}
	second := map[string]any{"path": filepath.Join(root, "b"), "content": "other"}
	if !write.Confirm(first) || !write.Confirm(second) {
		t.Fatal("unexpected refusal")
	}
	first["content"] = "changed"
	if result := write.Run(first); result.Success {
		t.Fatal("changed parameters accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "a")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if result := write.Run(second); !result.Success {
		t.Fatalf("unrelated approval was lost: %+v", result)
	}
}
