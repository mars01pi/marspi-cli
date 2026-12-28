package cmd

import (
	"errors"
	"fmt"
	"io"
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
	command := &cobra.Command{
		Use:   "session",
		Short: "Manage interactive sessions",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return listSessions(command, cfg)
		},
	}
	command.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List interactive sessions",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return listSessions(command, cfg)
		},
	})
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
	return &cobra.Command{
		Use:   "resume <session-id>",
		Short: "Resume an interactive session",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			if err := applyInteractivePermission(cfg, *permission); err != nil {
				return err
			}
			path, err := resolveSessionPath(cfg, args[0])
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
}

func applyInteractivePermission(cfg *config.Config, value string) error {
	if value != "" {
		cfg.Permission = value
	}
	_, err := permissions.ParseMode(cfg.Permission)
	return err
}

func listSessions(command *cobra.Command, cfg *config.Config) error {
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
		_, _ = io.WriteString(command.OutOrStdout(), "No sessions.\n")
		return nil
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
