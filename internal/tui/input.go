package tui

import (
	"context"
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/runtime"
	"github.com/mars/marspi-cli/internal/ui"
)

func (m *Model) inConfirm() bool { return m.confirmID != 0 }

func (m *Model) beginConfirm(message string, id uint64) {
	m.resetConfirmView()
	m.confirmMsg = message
	m.confirmID = id
	m.ta.Reset()
	m.ta.SetHeight(replInputMinRows)
	m.ta.SetWidth(m.width - 4)
	m.ta.Prompt = "? "
	m.ta.Placeholder = i18n.T("tui.yn")
	m.ta.Focus()
	m.statusBar = i18n.T("approval.keys")
	title, _, _ := strings.Cut(message, "\n")
	m.pushHist("confirm", title)
	m.resizeViewport()
}

func (m *Model) endConfirm() {
	m.resetConfirmView()
	m.confirmMsg = ""
	m.confirmID = 0
	m.ta.Reset()
	m.ta.SetHeight(replInputMinRows)
	m.ta.Prompt = "❯ "
	m.ta.Placeholder = i18n.T("tui.prompt")
	m.ta.Focus()
	m.statusBar = ""
	m.resizeViewport()
}

func (m *Model) handleConfirmSubmit() (tea.Model, tea.Cmd) {
	input := strings.TrimSpace(strings.ToLower(m.ta.Value()))
	m.ta.Reset()
	switch input {
	case "y", "yes":
		return m.answerConfirm(true)
	case "n", "no":
		return m.answerConfirm(false)
	default:
		m.statusBar = i18n.T("approval.answer")
		return m, nil
	}
}

func (m *Model) submit() (tea.Model, tea.Cmd) {
	if m.confirmID != 0 {
		return m.handleConfirmSubmit()
	}
	input := strings.TrimSpace(m.ta.Value())
	if input == "" {
		return m, nil
	}
	files := m.selectedFiles
	m.selectedFiles = nil
	if m.index != nil {
		m.index.cancel()
		m.index = nil
	}
	m.ta.Reset()
	m.ta.SetHeight(replInputMinRows)
	m.resizeViewport()

	if runtime.IsQuit(input) {
		m.quitting = true
		return m, tea.Quit
	}
	m.pushUserInput(input)
	done, err := m.session.SubmitWithFiles(m.ctx, input, files)
	if err != nil {
		m.pushHist("error", err.Error())
		return m, nil
	}
	m.running = true
	m.spinText = i18n.T("tui.running")
	m.statusBar = ""
	m.usage = ""
	return m, func() tea.Msg {
		outcome := <-done
		event := ui.Event{Kind: ui.EvDone}
		if outcome.Err != nil && !errors.Is(outcome.Err, context.Canceled) {
			event.Text = outcome.Err.Error()
		}
		m.Post(event)
		return nil
	}
}

func (m *Model) answerConfirm(yes bool) (tea.Model, tea.Cmd) {
	if m.confirmID != 0 {
		accepted := m.session.Approve(m.confirmID, yes)
		m.endConfirm()
		if !accepted {
			return m, nil
		}
		if yes {
			m.pushHist("success", i18n.T("tui.confirmed"))
		} else {
			m.pushHist("warning", i18n.T("tui.declined"))
		}
	}
	return m, nil
}

func (m *Model) insertNewline(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// 先增高再插入换行，避免 height=1 时 repositionView 把第一行滚出视口。
	next := m.inputLineCount() + 1
	if next > replInputMaxRows {
		next = replInputMaxRows
	}
	if next > m.ta.Height() {
		m.ta.SetHeight(next)
		m.resizeViewport()
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.adjustInputHeight()
	return m, cmd
}

func (m *Model) scrollHistory(up bool, lines int) (tea.Model, tea.Cmd) {
	m.autoScroll = false
	if up {
		m.vp.ScrollUp(lines)
	} else {
		m.vp.ScrollDown(lines)
		if m.vp.AtBottom() {
			m.autoScroll = true
		}
	}
	return m, nil
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case filesLoaded:
		m.receiveFiles(msg)
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ta.SetWidth(msg.Width - 4)
		m.adjustInputHeight()
		m.ta, _ = m.ta.Update(msg)
		m.rebuildViewport()
		return m, m.loadFiles()

	case tickMsg:
		if m.running && m.spinText != "" {
			m.spinIdx++
		}
		m.refreshStreamViewport()
		return m, m.tickCmd()

	case agentEventMsg:
		cmd := m.drainAgentEvents(msg.ev)
		return m, tea.Batch(m.loadFiles(), cmd)

	case tea.MouseMsg:
		if m.inConfirm() {
			switch msg.Type {
			case tea.MouseWheelUp:
				m.confirmView.ScrollUp(3)
			case tea.MouseWheelDown:
				m.confirmView.ScrollDown(3)
			}
			return m, nil
		}
		if msg.Type == tea.MouseWheelUp {
			return m.scrollHistory(true, 3)
		}
		if msg.Type == tea.MouseWheelDown {
			return m.scrollHistory(false, 3)
		}

	case tea.KeyMsg:
		if m.confirmID != 0 {
			if m.confirmScroll(msg.Type) {
				return m, nil
			}
			switch strings.ToLower(msg.String()) {
			case "ctrl+c":
				m.session.Cancel()
				m.endConfirm()
				return m, nil
			case "y":
				return m.answerConfirm(true)
			case "n":
				return m.answerConfirm(false)
			case "enter":
				return m.handleConfirmSubmit()
			case "esc":
				return m.answerConfirm(false)
			}
			var cmd tea.Cmd
			m.ta, cmd = m.ta.Update(msg)
			return m, cmd
		}

		if !m.running && m.completionKey(msg) {
			return m, nil
		}

		switch msg.String() {
		case "pgup", "ctrl+u":
			return m.scrollHistory(true, m.vp.Height)
		case "pgdown", "ctrl+d":
			return m.scrollHistory(false, m.vp.Height)
		case "ctrl+o":
			m.showTools = !m.showTools
			m.rebuildViewport()
			return m, nil
		case "ctrl+b":
			if !m.toggleLastThink() {
				m.statusBar = i18n.T("tui.nothought")
			}
			return m, nil
		}

		if m.running {
			switch msg.String() {
			case "esc", "ctrl+c":
				m.session.Cancel()
				m.pushHist("warning", i18n.T("tui.stopping"))
				return m, nil
			case "enter":
				if runtime.IsStop(strings.TrimSpace(m.ta.Value())) {
					m.session.Cancel()
					m.ta.Reset()
					m.pushHist("warning", i18n.T("tui.stopping"))
					m.adjustInputHeight()
				}
				return m, nil
			}
		}

		switch msg.String() {
		case "enter":
			return m.submit()
		case "ctrl+j", "alt+enter", "shift+enter":
			return m.insertNewline(msg)
		case "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.adjustInputHeight()
	return m, tea.Batch(m.loadFiles(), cmd)
}
