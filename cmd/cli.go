package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/headless"
	"github.com/mars/marspi-cli/internal/permissions"
	"github.com/mars/marspi-cli/internal/ui"
)

func Execute(cfg *config.Config, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	code := 0
	var doctor bool
	var permission string
	var sessionID string
	root := &cobra.Command{
		Use: "marspi-cli", Short: "Marspi coding assistant", Args: cobra.NoArgs,
		Version: config.Version, SilenceErrors: true, SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			if doctor {
				code = DoctorWithPrinter(cfg, ui.NewPrinterWithIO(stdin, stdout))
				return nil
			}
			if permission != "" {
				cfg.Permission = permission
			}
			if _, err := permissions.ParseMode(cfg.Permission); err != nil {
				return err
			}
			path, err := resolveSessionPath(cfg, sessionID)
			if err != nil {
				return err
			}
			code = 1
			if err := NewAppWithIO(cfg, stdin, stdout, stderr).RunSessionContext(command.Context(), path); err != nil {
				return err
			}
			code = 0
			return nil
		},
	}
	root.SetVersionTemplate("marspi-cli v{{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.Flags().BoolVar(&doctor, "doctor", false, "run environment diagnostics and exit")
	root.PersistentFlags().StringVar(&permission, "permission", "", "tool permission mode: legacy, read-only, workspace-write or full-access")
	root.PersistentFlags().StringVar(&sessionID, "session", "", "resume an interactive session by id")
	root.AddCommand(&cobra.Command{
		Use: "flash-ext", Short: "Run the OpenAI-compatible proxy", DisableFlagParsing: true,
		RunE: func(command *cobra.Command, args []string) error {
			code = 1
			if err := RunFlashExt(cfg, args); errors.Is(err, flag.ErrHelp) {
				code = 0
				return nil
			} else if err != nil {
				return fmt.Errorf("flash-ext: %w", err)
			}
			code = 0
			return nil
		},
	})
	root.AddCommand(runCommand(cfg, &code, &permission, &sessionID))
	root.AddCommand(sessionCommand(cfg, &code, &permission, stdin, stdout, stderr))
	root.AddCommand(resumeCommand(cfg, &code, &permission, stdin, stdout, stderr))
	if len(args) > 0 && (args[0] == "-doctor" || args[0] == "-version" || args[0] == "-help") {
		args = append([]string{"-" + args[0]}, args[1:]...)
	}
	root.SetArgs(append([]string{}, args...))
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		if !errors.Is(err, ErrConfig) {
			fmt.Fprintln(stderr, "error:", err)
		}
		if code == 0 {
			return 2
		}
	}
	return code
}

func runCommand(cfg *config.Config, code *int, permission, sessionID *string) *cobra.Command {
	var jsonOutput, streamJSON bool
	var timeout time.Duration
	command := &cobra.Command{
		Use: "run [prompt]", Short: "Run one prompt and exit",
		Long: "Run a single prompt with optional piped context. The default permission mode is read-only. No interactive session is loaded or saved.",
		RunE: func(command *cobra.Command, args []string) error {
			if *sessionID != "" {
				return errors.New("--session cannot be used with run")
			}
			if *permission != "" {
				cfg.Permission = *permission
			} else {
				cfg.Permission = string(permissions.ReadOnly)
			}
			if _, err := permissions.ParseMode(cfg.Permission); err != nil {
				return err
			}
			if timeout < 0 {
				return errors.New("--timeout must be positive or zero")
			}
			input, err := readPrompt(command.InOrStdin(), args)
			if err != nil {
				return err
			}
			if ok, message := cfg.ProviderReady(); !ok {
				return errors.New(message)
			}
			format := headless.Text
			if jsonOutput {
				format = headless.JSON
			}
			if streamJSON {
				format = headless.JSONLines
			}
			ctx, stop := signal.NotifyContext(command.Context(), os.Interrupt)
			defer stop()
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}
			*code = 1
			err = runOnce(ctx, cfg, input, format, command.OutOrStdout(), command.ErrOrStderr())
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				*code = 124
			case errors.Is(err, context.Canceled):
				*code = 130
			case err == nil:
				*code = 0
			}
			return err
		},
	}
	command.Flags().BoolVar(&jsonOutput, "json", false, "write one JSON result")
	command.Flags().BoolVar(&streamJSON, "stream-json", false, "stream newline-delimited JSON events")
	command.Flags().DurationVar(&timeout, "timeout", 0, "overall task timeout, for example 2m")
	command.MarkFlagsMutuallyExclusive("json", "stream-json")
	return command
}

func readPrompt(reader io.Reader, args []string) (string, error) {
	prompt := strings.Join(args, " ")
	if file, ok := reader.(*os.File); ok {
		info, err := file.Stat()
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			reader = nil
		}
	}
	if reader != nil {
		data, err := io.ReadAll(reader)
		if err != nil {
			return "", fmt.Errorf("read stdin: %w", err)
		}
		if len(data) > 0 {
			if prompt != "" {
				prompt += "\n\n"
			}
			prompt += string(data)
		}
	}
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("provide a prompt or pipe input to run")
	}
	return prompt, nil
}

func runOnce(ctx context.Context, cfg *config.Config, input string, format headless.Format, stdout, stderr io.Writer) error {
	printer := ui.NewPrinterWithStreams(strings.NewReader(""), stdout, stderr)
	printer.SetHooks(&ui.Hooks{
		Silent: true, Confirm: func(string) bool { return false },
		OnEvent: func(event ui.Event) {
			if event.Kind == ui.EvWarning || event.Kind == ui.EvError {
				fmt.Fprintln(stderr, event.Text)
			}
		},
	})
	var root *os.Root
	var err error
	if cfg.Permission == string(permissions.ReadOnly) {
		root, err = os.OpenRoot(cfg.ProjectRoot)
		if err != nil {
			return fmt.Errorf("open project: %w", err)
		}
		defer root.Close()
	}
	app := newAppWithIO(cfg, printer, root, true, strings.NewReader(""), stdout)
	defer app.Close()
	active, err := app.openSession("")
	if err != nil {
		return err
	}
	defer active.Close()
	return headless.Run(ctx, active, input, format, stdout)
}
