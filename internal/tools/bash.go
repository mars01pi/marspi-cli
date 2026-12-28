package tools

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/mars/marspi-cli/internal/toolresult"
)

// bashTool 执行 shell 命令，60s 超时。
type bashTool struct {
	Base
	c *ctx
}

func (t *bashTool) Name() string { return "bash" }
func (t *bashTool) Description() string {
	return "Execute a shell command and return its exit code and combined stdout/stderr (timeout after 60s)"
}
func (t *bashTool) UseSpinner() bool  { return true }
func (t *bashTool) PreviewLines() int { return 100 }
func (t *bashTool) PreviewWidth() int { return 150 }
func (t *bashTool) Params() []Param {
	return []Param{
		{Name: "cmd", Type: "string", Desc: "The shell command to execute, e.g., 'ls -la' or 'git status'"},
	}
}
func (t *bashTool) Confirm(args map[string]any) bool {
	cmd, _ := argStr(args, "cmd")
	dangerous, reason := checkCommandSafety(cmd)
	if !dangerous {
		return true
	}
	return t.c.console.PromptApply("Execute dangerous cmd (" + reason + ")? " + cmd)
}
func (t *bashTool) Run(args map[string]any) Result {
	return t.RunCtx(context.Background(), ExecutionMeta{}, args)
}

func (t *bashTool) RunCtx(ctx context.Context, _ ExecutionMeta, args map[string]any) Result {
	cmdStr, _ := argStr(args, "cmd")
	if strings.TrimSpace(cmdStr) == "" {
		return Fail("error: bash requires a non-empty command")
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "-c", cmdStr)
	configureShell(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	ctxErr := runCtx.Err()
	output := bashOutput(cmdStr, out)
	switch {
	case errors.Is(ctxErr, context.DeadlineExceeded):
		return Fail(toolresult.BashTimeout + "\n" + output)
	case errors.Is(ctxErr, context.Canceled):
		return Fail(toolresult.BashCanceled + "\n" + output)
	case err == nil:
		return OK(toolresult.BashExitPrefix + "0\n" + output)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
		return Fail(toolresult.BashExitPrefix + itoa(exitErr.ExitCode()) + "\n" + output)
	}
	// Start failures, signals and pipe errors have no normal exit code.
	return Fail("error: bash: " + err.Error() + "\n" + output)
}

func bashOutput(cmdStr string, out []byte) string {
	lines := strings.Split(string(out), "\n")
	// 去掉末尾空行产生的空串
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	lines = processBashOutput(cmdStr, lines)
	res := strings.TrimSpace(strings.Join(lines, "\n"))
	if res == "" {
		res = "(empty)"
	}
	return res
}
