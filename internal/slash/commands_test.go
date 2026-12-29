package slash_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/slash"
)

func TestCommandNamesAndAliases(t *testing.T) {
	commands := slash.Commands()
	names := map[string]bool{}
	for _, c := range commands {
		for _, token := range []string{c.Name, c.Alias} {
			if names[token] || !strings.HasPrefix(token, "/") {
				t.Fatalf("duplicate or invalid name %q", token)
			}
			names[token] = true
			if name, args := slash.Parse(token); name != c.Name || args != "" {
				t.Fatalf("parse %q = %q %q", token, name, args)
			}
		}
	}
	for _, input := range []string{"hello", "/unknown", "/quit later", "/s now", "/help me", "/new project", "/compact this", "/looping", "/df/list", "/tmp/file", "/NEW", "/new\nnext"} {
		if name, _ := slash.Parse(input); name != "" {
			t.Errorf("%q incorrectly dispatched to %q", input, name)
		}
	}
	for input, want := range map[string][2]string{
		"/df --no-push review": {"/devflow", "--no-push review"},
		"/devflow list":        {"/devflow", "list"},
		"/sv resume  ab":       {"/supervise", "resume  ab"},
		"/supervise fix bug":   {"/supervise", "fix bug"},
		"/l  do work ":         {"/loop", "do work"},
		"/lg repair":           {"/loopg", "repair"},
		"/g obsolete":          {"/goal", "obsolete"},
		"/s":                   {"/stop", ""},
		"/q":                   {"/quit", ""},
		"/h":                   {"/help", ""},
		"/n":                   {"/new", ""},
		"/c":                   {"/compact", ""},
	} {
		if name, args := slash.Parse(input); name != want[0] || args != want[1] {
			t.Errorf("parse %q = %q %q, want %q", input, name, args, want)
		}
	}
	defer i18n.SetLang("en")
	for _, lang := range []string{"en", "zh"} {
		i18n.SetLang(lang)
		for _, c := range commands {
			if c.Description() == "" {
				t.Errorf("%s missing description for %s", lang, c.Name)
			}
		}
	}
}

func TestPrefixMatches(t *testing.T) {
	for prefix, want := range map[string][]string{
		"/he": {"/help"}, "/df": {"/devflow"}, "/l": {"/loop", "/loopg"},
		"/s": {"/stop", "/supervise"}, "/sv": {"/supervise"}, "/lg": {"/loopg"},
		"/goal": nil, "/g": nil, "": nil, "hello": nil, "/h ": nil, "/new\n": nil, "/tmp/a": nil,
	} {
		var got []string
		for _, c := range slash.Match(prefix) {
			got = append(got, c.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("matches for %q = %v, want %v", prefix, got, want)
		}
	}
	all := slash.Match("/")
	if len(all) != 9 || all[0].Name != "/help" {
		t.Fatalf("unexpected commands: %v", all)
	}
}
