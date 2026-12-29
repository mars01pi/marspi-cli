package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/agentctx"
	"github.com/mars/marspi-core/llm"
)

func (a *Session) newSession(path, systemPrompt string) (*agentctx.Manager, error) {
	history := agentctx.NewWithModel(a.cfg.MaxContext, a.modelClient(), a.console)
	if path == "" {
		history.AppendSystem(systemPrompt)
		return history, nil
	}
	messages, err := (session.File{Path: path}).Load()
	if err != nil {
		if !errors.Is(err, session.ErrCorrupt) {
			return nil, err
		}
		a.console.Warning(err.Error())
	}
	history.Messages = messages
	if history.Len() == 0 {
		history.AppendSystem(systemPrompt)
	}
	return history, nil
}

func (a *Session) modelClient() llm.Model {
	if a.runner.Model != nil {
		return a.runner.Model
	}
	return llm.FromProvider(a.runner.Provider)
}

func (a *Session) runSession(runCtx context.Context, history *agentctx.Manager, path, input string) (agent.RunResult, error) {
	result, runErr := a.runner.Run(runCtx, history, input)
	// A canceled approval may return false before cancellation reaches the
	// model's child context. Resolve that ambiguity before joining save errors.
	if result.StopReason == agent.StopError {
		if err := a.approvalError(); err != nil {
			runErr = err
			result.StopReason = agent.StopCanceled
			if errors.Is(err, context.DeadlineExceeded) {
				result.StopReason = agent.StopTimeout
			}
		}
	}
	history.ClearRuntimeInjections()
	if path == "" {
		return result, runErr
	}
	if saveErr := (session.File{Path: path}).Save(history.Messages); saveErr != nil {
		return result, errors.Join(runErr, fmt.Errorf("save session: %w", saveErr))
	}
	return result, runErr
}
