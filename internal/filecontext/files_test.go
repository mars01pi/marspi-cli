package filecontext_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/filecontext"
)

func put(t *testing.T, dir, name, content string) {
	t.Helper()
	target := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestProjectFiles(t *testing.T) {
	dir := t.TempDir()
	allowed := []string{"app.go", "docs/你好 world.md", "internal/app.go"}
	blocked := []string{".env", "config/.env.local", ".marspicli/session/data.json", "node_modules/lib/main.js", "vendor/pkg/a.go", "key.pem", "id_rsa", "credentials.json", "bad\nname"}
	for _, path := range slices.Concat(allowed, blocked) {
		put(t, dir, path, "text")
	}
	got, err := filecontext.List(t.Context(), dir)
	if err != nil || !slices.Equal(got, allowed) {
		t.Fatalf("files=%q err=%v", got, err)
	}
	for _, path := range append(blocked, "../other", "docs/../app.go", filepath.Join(dir, "app.go"), "docs", "./app.go", "missing", "a\\b") {
		if _, err := filecontext.Load(t.Context(), dir, []string{path}); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := filecontext.List(ctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled list: %v", err)
	}
	if _, err := filecontext.Load(ctx, dir, allowed); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled load: %v", err)
	}
}

func TestLinksRejectedAtSubmission(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "sub/local", "data")
	outside := t.TempDir()
	put(t, outside, "private", "elsewhere")
	for link, target := range map[string]string{"out": filepath.Join(outside, "private"), "in": "sub/local", "nested": "sub"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip(err)
		}
	}
	paths, err := filecontext.List(t.Context(), dir)
	if err != nil || !slices.Equal(paths, []string{"sub/local"}) {
		t.Fatalf("paths=%q err=%v", paths, err)
	}
	for _, name := range []string{"out", "in", "nested/local"} {
		if _, err := filecontext.Load(t.Context(), dir, []string{name}); err == nil {
			t.Errorf("followed link %q", name)
		}
	}
}

func initRepo(t *testing.T) (string, func(...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		if data, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git: %s %v", data, err)
		}
	}
	git("init", "-q")
	return dir, git
}

func TestGitIgnoredFiles(t *testing.T) {
	dir, git := initRepo(t)
	put(t, dir, "sub/ignored.log", "ignored")
	put(t, dir, "sub/keep.txt", "ok")
	put(t, dir, "sub/文 档.md", "reference")
	put(t, dir, "sub/tracked.log", "tracked")
	git("add", "-f", "sub/tracked.log")
	put(t, dir, ".gitignore", "*.log\n")
	root := filepath.Join(dir, "sub")
	paths, err := filecontext.List(t.Context(), root)
	if err != nil || !slices.Equal(paths, []string{"keep.txt", "tracked.log", "文 档.md"}) {
		t.Fatalf("files=%q err=%v", paths, err)
	}
	got, err := filecontext.Load(t.Context(), root, paths)
	if err != nil || !strings.Contains(got, "文 档.md") || !strings.Contains(got, "reference") || !strings.Contains(got, "tracked.log") {
		t.Fatalf("git selection=%q err=%v", got, err)
	}
	put(t, dir, ".gitignore", "*.log\nkeep.txt\n")
	if _, err := filecontext.Load(t.Context(), root, paths); err == nil {
		t.Fatal("attached a newly ignored file")
	}
}

func TestFileContextLimits(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		put(t, dir, name, "small")
	}
	put(t, dir, "binary", "a\x00b")
	put(t, dir, "invalid", "\xff")
	put(t, dir, "huge", strings.Repeat("z", 32769))
	for _, name := range []string{"one", "two"} {
		put(t, dir, name, strings.Repeat("x", 32768))
	}
	for _, files := range [][]string{{"binary"}, {"invalid"}, {"huge"}, {"one", "two", "a"}, {"a", "b", "c", "d", "e", "f"}} {
		if got, err := filecontext.Load(t.Context(), dir, files); err == nil || got != "" {
			t.Errorf("expected rejection for %v", files)
		}
	}
	got, err := filecontext.Load(t.Context(), dir, []string{"one", "two", "one"})
	if err != nil || strings.Count(got, strings.Repeat("x", 32768)) != 2 {
		t.Fatalf("exact limit with duplicate: %v", err)
	}
}

func TestGitReplacedDirectory(t *testing.T) {
	dir, git := initRepo(t)
	put(t, dir, "src/main.go", "tracked")
	git("add", "-f", "src/main.go")
	if err := os.Rename(filepath.Join(dir, "src"), filepath.Join(dir, ".hidden")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".hidden", filepath.Join(dir, "src")); err != nil {
		t.Skip(err)
	}
	if paths, err := filecontext.List(t.Context(), dir); err != nil || len(paths) != 0 {
		t.Fatalf("git search through replaced directory: %q err=%v", paths, err)
	}
	if _, err := filecontext.Load(t.Context(), dir, []string{"src/main.go"}); err == nil {
		t.Fatal("attached file via replaced directory")
	}
}
