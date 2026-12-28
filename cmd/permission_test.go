package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/config"
)

func TestHeadlessPermissionModes(t *testing.T) {
	for _, test := range []struct {
		name       string
		permission string
		wantStatus string
		wantFile   bool
	}{
		{name: "default read-only", wantStatus: "failed", wantFile: false},
		{name: "workspace approval denied", permission: "workspace-write", wantStatus: "denied", wantFile: false},
		{name: "full access", permission: "full-access", wantStatus: "completed", wantFile: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := runConfig(t, func(writer http.ResponseWriter, request *http.Request) {
				var body struct {
					Messages []struct {
						Role      string `json:"role"`
						Content   string `json:"content"`
						ToolCalls []any  `json:"tool_calls"`
					}
				}
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				last := body.Messages[len(body.Messages)-1]
				if last.Role == "tool" {
					fmt.Fprint(writer, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`)
					return
				}
				arguments, _ := json.Marshal(map[string]string{
					"path": filepath.Join(mustWorkingDirectory(t), "permission.txt"), "content": "created",
				})
				fmt.Fprintf(writer, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"write-1","type":"function","function":{"name":"write","arguments":%q}}]}}]}`, string(arguments))
			})
			args := []string{"run", "--stream-json"}
			if test.permission != "" {
				args = append(args, "--permission", test.permission)
			}
			args = append(args, "write a file")
			code, output, diagnostics := invoke(cfg, "", args...)
			if code != 0 || diagnostics != "" {
				t.Fatalf("exit=%d diagnostics=%q output=%q", code, diagnostics, output)
			}
			if !strings.Contains(output, `"status":"`+test.wantStatus+`"`) {
				t.Fatalf("missing %s status in %s", test.wantStatus, output)
			}
			_, err := os.Stat(filepath.Join(cfg.ProjectRoot, "permission.txt"))
			if (err == nil) != test.wantFile {
				t.Fatalf("file existence=%v, want %v, err=%v output=%s", err == nil, test.wantFile, err, output)
			}
		})
	}
}

func mustWorkingDirectory(t *testing.T) string {
	t.Helper()
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return workingDirectory
}

func TestPermissionFlagRejectsUnknownMode(t *testing.T) {
	cfg := &config.Config{APIKey: "fake"}
	code, output, diagnostics := invoke(cfg, "", "run", "--permission", "unsafe", "prompt")
	if code != 2 || output != "" || !strings.Contains(diagnostics, "invalid permission mode") {
		t.Fatalf("exit=%d output=%q diagnostics=%q", code, output, diagnostics)
	}
}
