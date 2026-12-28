package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mars/marspi-graph/orchestrator"
)

// runGraphLoopEngine 用 marspi-graph CodingLoop 跑 Implementer→Verifier→Updater。
// 与 runLoopEngine（命令式旧实现）并存，供 /loopg 试用。
func (a *Session) runGraphLoopEngine(ctx context.Context, goal string, maxIter int) error {
	if ctx == nil {
		ctx = context.Background()
	}
	threadID := fmt.Sprintf("coding-loop-%d", time.Now().UnixNano())
	res, err := orchestrator.RunCodingLoop(ctx, orchestrator.CodingLoopConfig{
		Goal:         goal,
		MaxIter:      maxIter,
		SystemPrompt: a.systemPrompt,
		Model:        a.modelClient(),
		Provider:     a.runner.Provider,
		Registry:     a.runner.Registry,
		Reporter:     a.console,
		Events:       a.runner.Events,
		MaxContext:   a.cfg.MaxContext,
		MaxIterAgent: a.cfg.MaxIter,
		Stream:       a.cfg.Stream,
		ThreadID:     threadID,
	})
	if err != nil {
		if ctx.Err() != nil {
			a.console.Warning("Graph loop stopped.")
			return err
		}
		return fmt.Errorf("Graph loop error: %w", err)
	}
	if res.Success {
		a.console.Success(res.Message)
		return nil
	}
	return errors.New(res.Message)
}

// parseGraphLoopGoal 解析 /loopg 或 /lg 命令。
func parseGraphLoopGoal(userInput string) (goal string, ok bool) {
	var rest string
	switch {
	case strings.HasPrefix(userInput, "/loopg "):
		rest = userInput[len("/loopg "):]
	case userInput == "/loopg":
		return "", false
	case strings.HasPrefix(userInput, "/lg "):
		rest = userInput[len("/lg "):]
	case userInput == "/lg":
		return "", false
	default:
		return "", false
	}
	goal = strings.TrimSpace(rest)
	return goal, goal != ""
}
