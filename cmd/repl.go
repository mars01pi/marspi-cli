package cmd

import (
	"context"
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/tui"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/logx"
)

func (a *App) runTUI(parent context.Context, active *runtime.Session) error {
	mode := a.provider.Model()
	if a.routed != nil {
		mode = fmt.Sprintf("smart-routing[%d]", a.routed.TotalProviders())
	}
	header := fmt.Sprintf("Marspi Cli v%s · %s · %s", config.Version, mode, a.cfg.ProjectRoot)
	if logx.Enabled() {
		header += " · debug"
	}

	ctx, cancel := context.WithCancel(parent)
	model := tui.New(ctx, active, header)
	a.console.SetHooks(&ui.Hooks{
		Silent: true, OnEvent: model.Post,
		Confirm: func(message string) bool {
			return active.Confirm(message, func(id uint64, text string) {
				model.Post(ui.Event{Kind: ui.EvConfirm, ApprovalID: id, Text: text})
			})
		},
	})
	defer a.console.SetHooks(nil)
	unsubscribe := active.Subscribe(func(event events.Event) { ui.RenderAgentEvent(model.Post, event) })
	defer unsubscribe()
	if logx.Enabled() {
		logx.SetSink(func(message string) {
			model.Post(ui.Event{Kind: ui.EvLine, Text: message, Style: "debug"})
		})
		defer logx.SetSink(nil)
	}
	defer active.Close()
	defer cancel()
	program := tea.NewProgram(model,
		tea.WithAltScreen(), tea.WithMouseCellMotion(),
		tea.WithInput(a.input), tea.WithOutput(a.output),
		tea.WithContext(ctx), tea.WithoutSignalHandler(),
	)
	_, err := program.Run()
	if parent.Err() != nil && errors.Is(err, tea.ErrProgramKilled) {
		return parent.Err()
	}
	return err
}
