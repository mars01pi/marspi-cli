// Package slash defines the commands shared by interactive CLI frontends.
package slash

import (
	"slices"
	"strings"

	"github.com/mars/marspi-cli/internal/i18n"
)

const (
	Help      = "/help"
	New       = "/new"
	Compact   = "/compact"
	Stop      = "/stop"
	Loop      = "/loop"
	GraphLoop = "/loopg"
	Supervise = "/supervise"
	DevFlow   = "/devflow"
	Quit      = "/quit"
	Goal      = "/goal"
)

type Command struct {
	Name, Alias string
	TakesArgs   bool
	Deprecated  bool
}

// Display order also determines the initial completion for ambiguous prefixes.
var commands = []Command{
	{Name: Help, Alias: "/h"},
	{Name: New, Alias: "/n"},
	{Name: Compact, Alias: "/c"},
	{Name: Stop, Alias: "/s"},
	{Name: Loop, Alias: "/l", TakesArgs: true},
	{Name: GraphLoop, Alias: "/lg", TakesArgs: true},
	{Name: Supervise, Alias: "/sv", TakesArgs: true},
	{Name: DevFlow, Alias: "/df", TakesArgs: true},
	{Name: Quit, Alias: "/q"},
	{Name: Goal, Alias: "/g", TakesArgs: true, Deprecated: true},
}

func Commands() []Command { return slices.Clone(commands) }

func (c Command) Description() string { return i18n.T("command" + c.Name) }

// Parse returns an empty name for ordinary prompts. Commands like /new
// must match the whole input so a prompt like "/new project" stays literal.
func Parse(input string) (name, args string) {
	if !strings.HasPrefix(input, "/") {
		return "", ""
	}
	token, rest, hasSpace := strings.Cut(input, " ")
	for _, c := range commands {
		if (token == c.Name || token == c.Alias) && (!hasSpace || c.TakesArgs) {
			return c.Name, strings.TrimSpace(rest)
		}
	}
	return "", ""
}

// Match returns one entry per command, even when both spellings match.
func Match(prefix string) []Command {
	if !strings.HasPrefix(prefix, "/") {
		return nil
	}
	var matches []Command
	for _, c := range commands {
		if !c.Deprecated && (strings.HasPrefix(c.Name, prefix) || strings.HasPrefix(c.Alias, prefix)) {
			matches = append(matches, c)
		}
	}
	return matches
}
