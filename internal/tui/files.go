package tui

import (
	"context"
	"path"
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mars/marspi-cli/internal/i18n"
)

// A single asynchronous scan serves all the edits in one draft. A later
// draft ignores results from an older scan, even for the same prefix.
type fileIndex struct {
	cancel context.CancelFunc
	paths  []string
	ready  bool
	err    error
}

type filesLoaded struct {
	index *fileIndex
	paths []string
	err   error
}

func (m *Model) loadFiles() tea.Cmd {
	if m.index != nil || !m.menu.files || m.session == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	index := &fileIndex{cancel: cancel}
	m.index = index
	return func() tea.Msg {
		defer cancel()
		paths, err := m.session.ProjectFiles(ctx)
		return filesLoaded{index: index, paths: paths, err: err}
	}
}

func (m *Model) receiveFiles(msg filesLoaded) {
	if msg.index != m.index {
		return
	}
	m.index.paths, m.index.err, m.index.ready = msg.paths, msg.err, true
	if m.menu.files {
		m.menu = completionMenu{}
		m.resizeViewport()
	}
}

func (menu *completionMenu) suggestFiles(index *fileIndex) {
	menu.files = true
	switch {
	case index == nil || !index.ready:
		menu.notice = i18n.T("files.loading")
		return
	case index.err != nil:
		menu.notice = i18n.T("files.failed") + index.err.Error()
		return
	}
	query := strings.ToLower(menu.prefix[1:])
	// Prefer exact names over substring matches. Bound candidate allocations
	// even when a short query matches most of a large repository.
	const limit = 100
	var groups [5][]string
	for i, name := range index.paths {
		if query == "" && i == limit {
			break
		}
		lower := strings.ToLower(name)
		base := path.Base(lower)
		var rank int
		switch {
		case lower == query:
			rank = 0
		case base == query:
			rank = 1
		case strings.HasPrefix(lower, query):
			rank = 2
		case strings.HasPrefix(base, query):
			rank = 3
		case strings.Contains(lower, query):
			rank = 4
		default:
			continue
		}
		if len(groups[rank]) < limit {
			groups[rank] = append(groups[rank], name)
		}
	}
	for _, group := range groups {
		for _, name := range group {
			menu.matches = append(menu.matches, suggestion{label: fileToken(name), value: name})
			if len(menu.matches) == limit {
				return
			}
		}
	}
	if len(menu.matches) == 0 {
		menu.notice = i18n.T("files.empty")
	}
}

func fileToken(name string) string {
	if strings.IndexFunc(name, unicode.IsSpace) >= 0 {
		return `@"` + name + `"`
	}
	return "@" + name
}

// A mention is active only as long as its complete token is still present.
// Text alone never grants a new selection.
func hasToken(input, token string) bool {
	for {
		input = strings.TrimLeftFunc(input, unicode.IsSpace)
		// Skip spaces inside a quoted path. An @ in that filename must
		// never keep a separate, deleted attachment alive.
		start := 0
		if strings.HasPrefix(input, `@"`) {
			end := strings.IndexByte(input[2:], '"')
			if end < 0 {
				return false
			}
			start = 2 + end + 1
		}
		space := strings.IndexFunc(input[start:], unicode.IsSpace)
		if space < 0 {
			return input == token
		}
		if input[:start+space] == token {
			return true
		}
		input = input[start+space:]
	}
}

func (m *Model) retainFiles(input string) {
	if strings.HasPrefix(strings.TrimSpace(input), "/") {
		m.selectedFiles = nil
		return
	}
	m.selectedFiles = slices.DeleteFunc(m.selectedFiles, func(name string) bool {
		return !hasToken(input, fileToken(name))
	})
}
