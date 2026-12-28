package permissions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/tools"
	"github.com/mars/marspi-core/console"
)

func TestParseMode(t *testing.T) {
	for _, test := range []struct {
		input string
		want  Mode
	}{
		{"", Legacy}, {"legacy", Legacy}, {"READ_ONLY", ReadOnly},
		{"workspace-write", WorkspaceWrite}, {"full_access", FullAccess},
	} {
		got, err := ParseMode(test.input)
		if err != nil || got != test.want {
			t.Fatalf("ParseMode(%q) = %q, %v, want %q", test.input, got, err, test.want)
		}
	}
	if _, err := ParseMode("unsafe"); err == nil {
		t.Fatal("invalid mode was accepted")
	}
}

func TestPolicyModesAndRegistryGuard(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "note.txt")
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(inside, []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	base := tools.NewRegistry(tools.Options{Root: root, Host: console.Nop{}})
	defer base.Close()

	deny := func(string) bool { return false }
	readOnly := WrapRegistry(base, console.Nop{}, Policy{Mode: ReadOnly, Root: root, Approve: deny})
	defer readOnly.Close()
	if content, meta := readOnly.ExecuteQuiet("read", map[string]any{"path": inside}); !meta.Success || !strings.Contains(content.(string), "inside") {
		t.Fatalf("read-only read: content=%v meta=%+v", content, meta)
	}
	if _, meta := readOnly.ExecuteQuiet("write", map[string]any{"path": inside, "content": "changed"}); !meta.Denied || meta.Success {
		t.Fatalf("read-only write: %+v", meta)
	}
	if _, meta := readOnly.ExecuteQuiet("bash", map[string]any{"cmd": "printf no"}); !meta.Denied || meta.Success {
		t.Fatalf("read-only shell: %+v", meta)
	}
	if _, meta := readOnly.ExecuteQuiet("read", map[string]any{"path": outside}); !meta.Denied || meta.Success {
		t.Fatalf("read-only outside read: %+v", meta)
	}

	workspace := WrapRegistry(base, console.Nop{}, Policy{Mode: WorkspaceWrite, Root: root, Approve: deny})
	defer workspace.Close()
	if _, meta := workspace.ExecuteQuiet("write", map[string]any{"path": inside, "content": "changed"}); !meta.Denied {
		t.Fatalf("workspace write was not denied after failed approval: %+v", meta)
	}
	if _, meta := workspace.ExecuteQuiet("bash", map[string]any{"cmd": "printf no"}); !meta.Denied {
		t.Fatalf("workspace shell was not denied after failed approval: %+v", meta)
	}
	if _, meta := workspace.ExecuteQuiet("write", map[string]any{"path": outside, "content": "blocked"}); !meta.Denied {
		t.Fatalf("workspace outside write was not denied: %+v", meta)
	}

	full := WrapRegistry(base, console.Nop{}, Policy{Mode: FullAccess, Root: root, Approve: deny})
	defer full.Close()
	if _, meta := full.ExecuteQuiet("write", map[string]any{"path": inside, "content": "full"}); !meta.Success {
		t.Fatalf("full-access write: %+v", meta)
	}
	if _, meta := full.ExecuteQuiet("bash", map[string]any{"cmd": "printf ok"}); !meta.Success {
		t.Fatalf("full-access ordinary shell: %+v", meta)
	}
	if _, meta := full.ExecuteQuiet("bash", map[string]any{"cmd": "rm -rf ./nothing"}); !meta.Denied {
		t.Fatalf("full-access dangerous shell was not denied after failed approval: %+v", meta)
	}
	if _, meta := full.ExecuteQuiet("read", map[string]any{"path": outside}); !meta.Denied {
		t.Fatalf("full-access outside read was not denied after failed approval: %+v", meta)
	}
}
