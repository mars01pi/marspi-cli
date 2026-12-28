package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/session"
)

func IsQuit(input string) bool { return input == "/q" || input == "/quit" }
func IsStop(input string) bool { return input == "/s" || input == "/stop" }

func (a *Session) command(ctx context.Context, input string) (bool, error) {
	name, _, _ := strings.Cut(input, " ")
	switch name {
	case "/df", "/devflow":
		req, ok := parseDevflowRequest(input)
		if !ok {
			return true, errors.New("usage: /df <goal> | /df --workflow path.yaml <goal> | /df resume <threadID> | /df list | /df --no-push <goal>")
		}
		return true, a.runDevFlowEngine(ctx, req)
	case "/sv", "/supervise":
		req, ok := parseSuperviseRequest(input)
		if !ok {
			return true, errors.New("usage: /sv <goal> | /sv resume <threadID> | /sv list")
		}
		return true, a.runSupervisorEngine(ctx, req, 8)
	case "/lg", "/loopg":
		goal, ok := parseGraphLoopGoal(input)
		if !ok {
			return true, errors.New("usage: /loopg <goal>")
		}
		return true, a.runGraphLoopEngine(ctx, goal, 5)
	case "/l", "/loop":
		goal, ok := parseLoopGoal(input)
		if !ok {
			return true, errors.New("usage: /loop <goal>")
		}
		return true, a.runLoopEngine(ctx, goal, 5)
	case "/g", "/goal":
		a.console.Warning("/goal is deprecated. Use /loop <goal> instead.")
		return true, nil
	}
	switch {
	case IsStop(input):
		a.console.Warning("No task running.")
	case input == "/c" || input == "/compact":
		if err := a.history.FullCompactContext(ctx, a.runner.RequestOptions); err != nil {
			return true, err
		}
		if err := a.saveHistory(); err != nil {
			return true, fmt.Errorf("save session: %w", err)
		}
		a.console.Success("Full compact success.")
	case input == "/n" || input == "/new":
		if a.path != "" {
			if _, err := (session.File{Path: a.path}).Backup(); err != nil {
				return true, fmt.Errorf("back up session: %w", err)
			}
		}
		a.history.Clear()
		a.history.ClearRuntimeInjections()
		a.history.AppendSystem(a.systemPrompt)
		if err := a.saveHistory(); err != nil {
			return true, fmt.Errorf("save session: %w", err)
		}
		a.console.Success("New session created.")
	case input == "/h" || input == "/help":
		a.helper()
	default:
		return false, nil
	}
	return true, nil
}

// parseLoopGoal 解析 /loop 或 /l 命令的目标；格式不合法时 ok=false。
func parseLoopGoal(userInput string) (goal string, ok bool) {
	var rest string
	switch {
	case strings.HasPrefix(userInput, "/loop "):
		rest = userInput[6:]
	case userInput == "/loop":
		return "", false
	case strings.HasPrefix(userInput, "/l "):
		rest = userInput[3:]
	case userInput == "/l":
		return "", false
	default:
		return "", false
	}
	goal = strings.TrimSpace(rest)
	return goal, goal != ""
}

func (a *Session) saveHistory() error {
	if a.path == "" {
		return nil
	}
	return (session.File{Path: a.path}).Save(a.history.Messages)
}

func (a *Session) helper() {
	a.console.Text(i18n.T("cli.welcome"))
	a.console.Text(i18n.T("cli.help_intro"))
	for _, h := range i18n.HelpCommands {
		a.console.Text(fmt.Sprintf("  %-16s -- %s", h.Cmd, h.Desc()))
	}
}
