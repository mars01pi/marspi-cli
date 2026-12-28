package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/headless"
)

func runConfig(t *testing.T, handler http.HandlerFunc) *config.Config {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &config.Config{
		ProjectRoot: root, SessionDir: root, BasePersist: root, MemoryDir: root,
		Model: "test", APIURL: server.URL, APIKey: "fake", MaxContext: 100000, MaxIter: 3, Lang: "en",
	}
}

func invoke(cfg *config.Config, stdin string, args ...string) (int, string, string) {
	var out, diagnostics bytes.Buffer
	code := Execute(cfg, args, strings.NewReader(stdin), &out, &diagnostics)
	return code, out.String(), diagnostics.String()
}

func TestHeadlessPipeAndIsolatedTools(t *testing.T) {
	cfg := runConfig(t, func(writer http.ResponseWriter, req *http.Request) {
		var body struct {
			Messages []struct{ Content string }
			Tools    []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body.Messages) != 2 || !strings.Contains(body.Messages[0].Content, "non-interactive") || !strings.HasPrefix(body.Messages[1].Content, "review\n\nfirst\nlast") {
			t.Errorf("lost pipe input: %v", body.Messages)
		}
		tools := map[string]bool{"read": true, "view_image": true, "grep": true, "search": true, "attempt_completion": true}
		for _, item := range body.Tools {
			if !tools[item.Function.Name] {
				t.Errorf("unexpected tool %s", item.Function.Name)
			}
			delete(tools, item.Function.Name)
		}
		if len(tools) != 0 {
			t.Errorf("missing tools: %v", tools)
		}
		fmt.Fprint(writer, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"reviewed"}}]}`)
	})
	path := filepath.Join(cfg.SessionDir, "session.json")
	if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	code, output, diagnostics := invoke(cfg, "first\nlast", "run", "review")
	if code != 0 || output != "reviewed\n" || diagnostics != "" {
		t.Fatalf("exit=%d out=%q err=%q", code, output, diagnostics)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "preserve" {
		t.Fatalf("interactive history changed: %q %v", data, err)
	}
}

func TestRunJSONLiteralInputAndUsage(t *testing.T) {
	cfg := runConfig(t, func(writer http.ResponseWriter, req *http.Request) {
		data, _ := io.ReadAll(req.Body)
		if !bytes.Contains(data, []byte("/new")) {
			t.Error("slash command was not passed literally")
		}
		fmt.Fprint(writer, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":8,"completion_tokens":3}}`)
	})
	code, output, diagnostics := invoke(cfg, "/new", "run", "--json")
	var result struct {
		Session         string `json:"session_id"`
		Status, Content string
		Usage           map[string]int
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil || result.Session == "" || result.Status != "completed" || result.Content != "ok" || result.Usage["input_tokens"] != 8 || result.Usage["output_tokens"] != 3 || code != 0 || diagnostics != "" {
		t.Fatalf("exit=%d out=%q err=%q decode=%v", code, output, diagnostics, err)
	}
}

func TestStreamJSONFragmentsAndCorrelation(t *testing.T) {
	cfg := runConfig(t, func(writer http.ResponseWriter, req *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(writer, `data: {"choices":[{"delta":{"reasoning_content":"private","content":"a"}}]}

data: {"choices":[{"delta":{"content":"b"},"finish_reason":"stop"}]}

data: [DONE]

`)
	})
	cfg.Stream = true
	code, output, diagnostics := invoke(cfg, "", "run", "--stream-json", "prompt")
	if code != 0 || diagnostics != "" || strings.Contains(output, "private") {
		t.Fatalf("exit=%d out=%q err=%q", code, output, diagnostics)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var runID, messageID, answer string
	for index, line := range lines {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			runID, _ = event["run_id"].(string)
			if runID == "" || event["type"] != "run.started" {
				t.Fatal(line)
			}
		}
		if event["run_id"] != runID {
			t.Fatal(line)
		}
		switch event["type"] {
		case "message.started":
			messageID, _ = event["message_id"].(string)
		case "message.delta":
			if messageID == "" || event["message_id"] != messageID {
				t.Fatal(line)
			}
			answer += event["delta"].(string)
		}
		if index == len(lines)-1 && (event["type"] != "run.completed" || event["content"] != "ab") {
			t.Fatal(line)
		}
	}
	if answer != "ab" {
		t.Fatalf("deltas: %q", answer)
	}
}

func TestHeadlessDeniesUnavailableToolAndTotalsUsage(t *testing.T) {
	var calls atomic.Int32
	cfg := runConfig(t, func(writer http.ResponseWriter, req *http.Request) {
		if calls.Add(1) == 1 {
			fmt.Fprint(writer, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"blocked","type":"function","function":{"name":"write","arguments":"{\"path\":\"ignored\",\"content\":\"raw-tool-argument\"}"}}]}}],"usage":{"prompt_tokens":2}}`)
			return
		}
		fmt.Fprint(writer, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"unavailable"}}],"usage":{"prompt_tokens":3}}`)
	})
	code, output, diagnostics := invoke(cfg, "", "run", "--stream-json", "hello")
	if code != 0 || diagnostics != "" || calls.Load() != 2 || strings.Contains(output, "raw-tool-argument") || !strings.Contains(output, `"input_tokens":5`) {
		t.Fatalf("exit=%d out=%q err=%q", code, output, diagnostics)
	}
	if _, err := os.Stat(filepath.Join(cfg.ProjectRoot, "ignored")); !os.IsNotExist(err) {
		t.Fatalf("write tool created a file or stat failed: %v", err)
	}
	if strings.Count(output, `"tool_call_id":"blocked"`) != 2 || !strings.Contains(output, `"status":"failed"`) {
		t.Fatal(output)
	}
}

func TestRunFailureAndTimeout(t *testing.T) {
	cfg := runConfig(t, func(writer http.ResponseWriter, req *http.Request) {
		http.Error(writer, "rejected", http.StatusBadRequest)
	})
	code, output, diagnostics := invoke(cfg, "", "run", "--json", "request")
	if code != 1 || !strings.Contains(output, `"status":"failed"`) || !strings.Contains(diagnostics, "400") {
		t.Fatalf("exit=%d out=%q err=%q", code, output, diagnostics)
	}
	code, output, diagnostics = invoke(cfg, "", "run", "--stream-json", "--timeout", "1ns", "request")
	if code != 124 || !strings.Contains(output, `"type":"run.timeout"`) || !strings.Contains(diagnostics, "deadline") {
		t.Fatalf("exit=%d out=%q err=%q", code, output, diagnostics)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRunAbortsBeforeRequest(t *testing.T) {
	cfg := runConfig(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected model request")
		http.Error(w, "unexpected", http.StatusBadRequest)
	})
	err := runOnce(t.Context(), cfg, "prompt", headless.JSONLines, brokenWriter{}, io.Discard)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("broken output: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var output bytes.Buffer
	err = runOnce(ctx, cfg, "prompt", headless.JSONLines, &output, io.Discard)
	if !errors.Is(err, context.Canceled) || !strings.Contains(output.String(), `"type":"run.canceled"`) {
		t.Fatalf("canceled: %v, %s", err, output.String())
	}
}

func TestCLIFlags(t *testing.T) {
	for _, args := range [][]string{{"run"}, {"run", "--json", "--stream-json", "test"}, {"run", "--timeout", "-1s", "test"}, {"run", "missing-key"}, {"run", "--unknown"}} {
		code, output, diagnostics := invoke(&config.Config{}, "", args...)
		if code != 2 || output != "" || diagnostics == "" {
			t.Fatalf("%v exit=%d out=%q err=%q", args, code, output, diagnostics)
		}
	}
	for _, args := range [][]string{{"-version"}, {"--version"}, {"run", "--help"}, {"--help"}} {
		code, output, diagnostics := invoke(&config.Config{}, "", args...)
		if code != 0 || output == "" || diagnostics != "" {
			t.Fatalf("%v exit=%d out=%q err=%q", args, code, output, diagnostics)
		}
	}
}
