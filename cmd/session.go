package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/permissions"
	sessionstore "github.com/mars/marspi-cli/internal/session"
)

func resolveSessionPath(cfg *config.Config, id string) (string, error) {
	return sessionstore.NewStore(cfg.SessionDir).Path(id)
}

func sessionCommand(cfg *config.Config, code *int, permission *string, input io.Reader, output, errorOutput io.Writer) *cobra.Command {
	var listJSON bool
	command := &cobra.Command{
		Use:   "session",
		Short: "Manage interactive sessions",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return listSessions(command, cfg, false)
		},
	}
	listCommand := &cobra.Command{
		Use:   "list",
		Short: "List interactive sessions",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return listSessions(command, cfg, listJSON)
		},
	}
	listCommand.Flags().BoolVar(&listJSON, "json", false, "write session metadata as JSON")
	command.AddCommand(listCommand)
	command.AddCommand(&cobra.Command{
		Use:   "new",
		Short: "Create and open a new interactive session",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if err := applyInteractivePermission(cfg, *permission); err != nil {
				return err
			}
			if err := cfg.Initialize(); err != nil {
				return err
			}
			_, path, err := sessionstore.NewStore(cfg.SessionDir).New()
			if err != nil {
				return err
			}
			*code = 1
			if err := NewAppWithIO(cfg, input, output, errorOutput).RunSessionContext(command.Context(), path); err != nil {
				return err
			}
			*code = 0
			return nil
		},
	})
	return command
}

func resumeCommand(cfg *config.Config, code *int, permission *string, input io.Reader, output, errorOutput io.Writer) *cobra.Command {
	var last bool
	command := &cobra.Command{
		Use:   "resume [session-id]",
		Short: "Resume an interactive session",
		Args: func(command *cobra.Command, args []string) error {
			if len(args) > 1 {
				return fmt.Errorf("accepts at most 1 arg(s), received %d", len(args))
			}
			if last && len(args) > 0 {
				return errors.New("--last cannot be used with a session id")
			}
			return nil
		},
		RunE: func(command *cobra.Command, args []string) error {
			if err := applyInteractivePermission(cfg, *permission); err != nil {
				return err
			}
			id := ""
			var err error
			if len(args) == 1 {
				id = args[0]
			} else {
				id, err = chooseSession(command, cfg, input, last)
				if err != nil {
					return err
				}
			}
			path, err := resolveSessionPath(cfg, id)
			if err != nil {
				return err
			}
			*code = 1
			if err := NewAppWithIO(cfg, input, output, errorOutput).RunSessionContext(command.Context(), path); err != nil {
				return err
			}
			*code = 0
			return nil
		},
	}
	command.Flags().BoolVar(&last, "last", false, "resume the most recently updated valid session")
	return command
}

func applyInteractivePermission(cfg *config.Config, value string) error {
	if value != "" {
		cfg.Permission = value
	}
	_, err := permissions.ParseMode(cfg.Permission)
	return err
}

func listSessions(command *cobra.Command, cfg *config.Config, asJSON bool) error {
	if strings.TrimSpace(cfg.SessionDir) == "" {
		return errors.New("session directory is not configured")
	}
	if err := cfg.Initialize(); err != nil {
		return err
	}
	entries, err := sessionstore.NewStore(cfg.SessionDir).List()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		if asJSON {
			_, err := io.WriteString(command.OutOrStdout(), "[]\n")
			return err
		}
		_, _ = io.WriteString(command.OutOrStdout(), "No sessions.\n")
		return nil
	}
	if asJSON {
		return json.NewEncoder(command.OutOrStdout()).Encode(entries)
	}
	for _, entry := range entries {
		status := ""
		if entry.Corrupt {
			status = "\tcorrupt"
		}
		fmt.Fprintf(command.OutOrStdout(), "%s\t%d messages\t%s%s\n", entry.ID, entry.MessageCount, entry.Title, status)
	}
	return nil
}

func chooseSession(command *cobra.Command, cfg *config.Config, input io.Reader, last bool) (string, error) {
	if err := cfg.Initialize(); err != nil {
		return "", err
	}
	entries, err := sessionstore.NewStore(cfg.SessionDir).List()
	if err != nil {
		return "", err
	}
	valid := make([]sessionstore.Entry, 0, len(entries))
	for _, entry := range entries {
		if !entry.Corrupt {
			valid = append(valid, entry)
		}
	}
	if len(valid) == 0 {
		return "", errors.New("no resumable sessions found")
	}
	if last {
		return valid[0].ID, nil
	}
	_, _ = fmt.Fprintln(command.OutOrStdout(), "Select a session to resume:")
	for index, entry := range valid {
		_, _ = fmt.Fprintf(command.OutOrStdout(), "%d) %s\t%d messages\t%s\n", index+1, entry.ID, entry.MessageCount, entry.Title)
	}
	_, _ = fmt.Fprint(command.OutOrStdout(), "Selection: ")
	selection, err := readSelection(command.Context(), input)
	if err != nil {
		return "", err
	}
	selection = strings.TrimSpace(selection)
	if selection == "" {
		return "", errors.New("session selection canceled")
	}
	if number, err := strconv.Atoi(selection); err == nil {
		if number < 1 || number > len(valid) {
			return "", fmt.Errorf("session selection %q is out of range", selection)
		}
		return valid[number-1].ID, nil
	}
	for _, entry := range valid {
		if entry.ID == selection {
			return entry.ID, nil
		}
	}
	return "", fmt.Errorf("unknown session selection %q", selection)
}

func readSelection(ctx context.Context, input io.Reader) (string, error) {
	reader, cleanup, err := commandInput(ctx, input)
	if err != nil {
		return "", err
	}
	defer cleanup()
	var line []byte
	var one [1]byte
	for {
		n, err := reader.Read(one[:])
		if n > 0 {
			switch one[0] {
			case '\n':
				return string(line), nil
			case '\r':
			default:
				line = append(line, one[0])
			}
		}
		if err != nil {
			if len(line) > 0 && errors.Is(err, io.EOF) {
				return string(line), nil
			}
			return "", err
		}
	}
}
