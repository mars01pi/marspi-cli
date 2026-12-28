package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-core/console"
)

func TestReadOnlyProjectTools(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(project, "notes.txt")
	outside := filepath.Join(dir, "other.txt")
	for path, text := range map[string]string{inside: "marker inside", outside: "marker outside"} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	registry := NewReadOnlyRegistry(root, console.Nop{})
	defer registry.Close()
	for _, test := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"read", map[string]any{"path": inside}, "marker inside"},
		{"read", map[string]any{"path": "notes.txt"}, "marker inside"},
		{"grep", map[string]any{"pat": "marker"}, "marker inside"},
		{"search", map[string]any{"path": project, "pat": "**/*.txt"}, "notes.txt"},
		{"read", map[string]any{"path": outside}, ""},
		{"read", map[string]any{"path": "notes.txt", "offset": -1}, ""},
		{"grep", map[string]any{"path": "..", "pat": "marker"}, ""},
		{"search", map[string]any{"pat": "../*.txt"}, ""},
		{"view_image", map[string]any{"path": "../image.png"}, ""},
	} {
		result, meta := registry.ExecuteQuiet(test.tool, test.args)
		if meta.Success != (test.want != "") || !strings.Contains(result.(string), test.want) {
			t.Errorf("%s %v: result=%v meta=%+v", test.tool, test.args, result, meta)
		}
	}
	t.Run("outbound symlink", func(t *testing.T) {
		if err := os.Symlink("../other.txt", filepath.Join(project, "link.txt")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, meta := registry.ExecuteQuiet("read", map[string]any{"path": "link.txt"}); meta.Success {
			t.Error("read followed a link outside the project")
		}
		result, meta := registry.ExecuteQuiet("grep", map[string]any{"pat": "marker"})
		if !meta.Success || strings.Contains(result.(string), "marker outside") {
			t.Fatalf("grep result=%v meta=%+v", result, meta)
		}
	})
}
