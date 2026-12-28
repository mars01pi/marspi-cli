package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/permissions"
	"github.com/mars/marspi-cli/internal/prompt"
	"github.com/mars/marspi-cli/internal/routing"
	"github.com/mars/marspi-cli/internal/runtime"
	clitools "github.com/mars/marspi-cli/internal/tools"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/llm"
	"github.com/mars/marspi-core/logx"
	"github.com/mars/marspi-core/mcp"
	"github.com/mars/marspi-core/memory"
	"github.com/mars/marspi-core/rag"
	"github.com/mars/marspi-core/skill"
	"github.com/mars/marspi-core/tool"
	"github.com/mattn/go-isatty"
)

// ErrConfig 表示启动前配置校验未通过（错误信息已输出到终端）。
var ErrConfig = errors.New("configuration incomplete")

// App 聚合一次 CLI 运行的全部组件。
type App struct {
	cfg      *config.Config
	console  *ui.Printer
	provider llm.Provider
	routed   *routing.RoutedProvider
	registry *tool.Registry
	source   *tool.Registry
	prompt   *prompt.System
	runner   *agent.Runner
}

// NewApp 依据配置装配 App。
func NewApp(cfg *config.Config) *App {
	return newApp(cfg, ui.NewPrinter(), nil, false)
}

func newApp(cfg *config.Config, console *ui.Printer, readOnlyRoot *os.Root, nonInteractive bool) *App {
	i18n.SetLang(cfg.Lang)

	var registry *tool.Registry
	var skillDescriptions string
	if readOnlyRoot != nil {
		registry = clitools.NewReadOnlyRegistry(readOnlyRoot, console)
	} else {
		mem := memory.New(cfg.MemoryDir)
		skills := skill.New(nil)
		skills.AddBasePath(filepath.Join(cfg.BasePersist, "skills"))
		skillDescriptions = skills.Descriptions()

		var retriever rag.Retriever
		if cfg.RAGURL != "" {
			retriever = rag.NewHTTPRetriever(cfg.RAGURL, cfg.RAGAPIKey, 0)
		}
		registry = clitools.NewRegistry(clitools.Options{
			Root:      cfg.ProjectRoot,
			Host:      console,
			Memory:    mem,
			Skills:    skills,
			SearchKey: cfg.SearchKey,
			Retriever: retriever,
			RAGTopK:   cfg.RAGTopK,
		})
		if cfg.MCPEnabled {
			if mcpCfg, err := mcp.LoadMergedConfig(cfg.ProjectRoot); err != nil {
				console.Warning("Failed to load MCP config, MCP disabled: " + err.Error())
			} else if len(mcpCfg.MCPServers) > 0 {
				if err := registry.AddProvider(mcp.NewProvider(mcpCfg)); err != nil {
					console.Warning("Failed to initialize MCP provider: " + err.Error())
				}
			}
		}
	}
	mode := cfg.Permission
	if readOnlyRoot != nil && strings.TrimSpace(mode) == "" {
		mode = string(permissions.ReadOnly)
	}
	parsedMode, err := permissions.ParseMode(mode)
	if err != nil {
		console.Warning(err.Error() + "; using legacy permission behavior")
		parsedMode = permissions.Legacy
	}
	source := registry
	registry = permissions.WrapRegistry(source, console, permissions.Policy{
		Mode:    parsedMode,
		Root:    cfg.ProjectRoot,
		Approve: console.PromptApply,
	})

	var provider llm.Provider = llm.NewProvider(cfg.Model, cfg.APIURL, cfg.APIKey)
	var routed *routing.RoutedProvider
	if cfg.Routing == "on" {
		if rp, err := routing.NewRoutedProviderFromFile(cfg.ProvidersFile); err == nil {
			rp.SetUI(console)
			routed = rp
			provider = rp
		} else {
			console.Warning("Failed to load " + cfg.ProvidersFile + ", falling back to single provider")
		}
	}
	model := llm.FromProvider(provider)
	sys := prompt.New(prompt.Options{
		ProjectRoot:       cfg.ProjectRoot,
		RulesPath:         filepath.Join(cfg.BasePersist, "MARS.md"),
		SkillDescriptions: skillDescriptions,
		NonInteractive:    nonInteractive || readOnlyRoot != nil,
		ToolNames:         registry.Names(),
	})

	runner := &agent.Runner{
		Model:      model,
		Provider:   provider,
		Registry:   registry,
		Events:     agent.NewEmitter(),
		MaxContext: cfg.MaxContext,
		MaxIter:    cfg.MaxIter,
		Stream:     cfg.Stream,
	}

	return &App{
		cfg: cfg, console: console, provider: provider, routed: routed, registry: registry, source: source,
		prompt: sys, runner: runner,
	}
}

// Run 启动交互式 REPL
func (a *App) Run() error {
	return a.RunSession(filepath.Join(a.cfg.SessionDir, "session.json"))
}

// RunSession starts an interactive frontend for the supplied session file.
func (a *App) RunSession(path string) error {
	defer func() { _ = a.Close() }()

	if err := a.cfg.Initialize(); err != nil {
		return err
	}
	if ok, msg := a.cfg.ProviderReady(); !ok {
		a.console.Error(strings.SplitN(msg, "\n", 2)[0])
		for _, line := range strings.Split(msg, "\n")[1:] {
			if line != "" {
				a.console.Text(line)
			}
		}
		return ErrConfig
	}

	active, err := a.openSession(path)
	if err != nil {
		return err
	}

	if os.Getenv("MARS_PLAIN") == "1" || !isatty.IsTerminal(os.Stdin.Fd()) {
		return a.runPlain(active)
	}
	return a.runTUI(active)
}

func (a *App) Close() error {
	var first error
	if a.registry != nil {
		first = a.registry.Close()
	}
	if a.source != nil && a.source != a.registry {
		if err := a.source.Close(); first == nil {
			first = err
		}
	}
	return first
}

// runPlain 使用单行 bufio REPL（管道或非 TTY 时）。
func (a *App) runPlain(active *runtime.Session) error {
	defer active.Close()
	mode := a.provider.Model()
	if a.routed != nil {
		mode = fmt.Sprintf("smart-routing[%d]", a.routed.TotalProviders())
	}
	fmt.Printf("%sMarspi Cli v%s%s | %s%s | %s%s\n\n",
		ui.Bold, config.Version, ui.Reset, ui.Dim, mode, a.cfg.ProjectRoot, ui.Reset)
	if logx.Enabled() {
		a.console.Text("debug logging enabled (MARS_DEBUG=1)")
	}
	logx.Debugf("provider model=%s url=%s routing=%s", a.provider.Model(), a.provider.APIURL(), a.cfg.Routing)

	unsubEvents := active.Subscribe(ConsoleSink(a.console))
	defer unsubEvents()

	for {
		a.console.Separator()
		fmt.Printf("%s%s❯%s ", ui.Bold, ui.Blue, ui.Reset)
		line, err := a.console.ReadLine()
		if err != nil && len(line) == 0 {
			break // EOF / Ctrl-D
		}
		userInput := strings.TrimSpace(line)
		if userInput == "" {
			continue
		}

		if runtime.IsQuit(userInput) {
			return nil
		}
		done, err := active.Submit(context.Background(), userInput)
		if err != nil {
			return err
		}
		if outcome := <-done; outcome.Err != nil {
			a.console.Error(outcome.Err.Error())
		}
	}
	return nil
}

func (a *App) openSession(path string) (*runtime.Session, error) {
	options := runtime.Options{Config: a.cfg, Runner: a.runner, Host: a.console, Path: path, SystemPrompt: a.prompt.Assemble()}
	if a.routed != nil {
		options.Router = a.routed
	}
	return runtime.New(options)
}
