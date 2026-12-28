package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/i18n"
	"github.com/mars/marspi-cli/internal/prompt"
	"github.com/mars/marspi-cli/internal/routing"
	"github.com/mars/marspi-cli/internal/session"
	clitools "github.com/mars/marspi-cli/internal/tools"
	"github.com/mars/marspi-cli/internal/ui"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/agentctx"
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
	model    llm.Model
	routed   *routing.RoutedProvider
	registry *tool.Registry
	mem      *memory.Manager
	skills   *skill.Manager
	prompt   *prompt.System
	runner   *agent.Runner
}

// NewApp 依据配置装配 App。
func NewApp(cfg *config.Config) *App {
	i18n.SetLang(cfg.Lang)
	console := ui.Console

	mem := memory.New(cfg.MemoryDir)
	skills := skill.New(nil)
	skills.AddBasePath(filepath.Join(cfg.BasePersist, "skills"))

	var retriever rag.Retriever
	if cfg.RAGURL != "" {
		retriever = rag.NewHTTPRetriever(cfg.RAGURL, cfg.RAGAPIKey, 0)
	}
	registry := clitools.NewRegistry(clitools.Options{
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
		SkillDescriptions: skills.Descriptions(),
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
		cfg: cfg, console: console, provider: provider, model: model, routed: routed, registry: registry,
		mem: mem, skills: skills, prompt: sys, runner: runner,
	}
}

// Run 启动交互式 REPL
func (a *App) Run() error {
	defer func() { _ = a.registry.Close() }()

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

	ctxFile := filepath.Join(a.cfg.SessionDir, "session.json")
	systemPrompt := a.prompt.Assemble()
	ctx, err := a.newSession(ctxFile, systemPrompt)
	if err != nil {
		return err
	}

	if os.Getenv("MARS_PLAIN") == "1" || !isatty.IsTerminal(os.Stdin.Fd()) {
		return a.runPlain(ctx, ctxFile, systemPrompt)
	}
	return a.runTUI(ctx, ctxFile, systemPrompt)
}

// runPlain 使用单行 bufio REPL（管道或非 TTY 时）。
func (a *App) runPlain(ctx *agentctx.Manager, ctxFile, systemPrompt string) error {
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

	unsubEvents := a.runner.Events.Subscribe(ConsoleSink(a.console))
	defer unsubEvents()

	reader := bufio.NewReader(os.Stdin)
	for {
		a.console.Separator()
		fmt.Printf("%s%s❯%s ", ui.Bold, ui.Blue, ui.Reset)
		line, err := reader.ReadString('\n')
		if err != nil {
			break // EOF / Ctrl-D
		}
		userInput := strings.TrimSpace(line)
		if userInput == "" {
			continue
		}

		if handled, quit := a.handleCommand(userInput, ctx, ctxFile, systemPrompt); quit {
			return nil
		} else if handled {
			continue
		}

		logx.Debugf("user input: %q", userInput)
		normal := userInput + ", Current date: " + nowStr()
		if a.routed != nil {
			a.routed.Route(userInput, ctx.ToolFingerprint(10))
		}
		if err := a.runSession(context.Background(), ctx, ctxFile, normal); err != nil {
			a.console.Error(err.Error())
		}
	}
	return nil
}

// handleCommand 处理内置斜杠命令。
// 返回 (handled, quit)：handled=true 表示斜杠命令已消费；quit=true 表示退出 REPL。
// 普通用户输入返回 (false, false)，由调用方进入 agent loop。
func (a *App) handleCommand(userInput string, ctx *agentctx.Manager, ctxFile, systemPrompt string) (handled, quit bool) {
	switch {
	case userInput == "/q" || userInput == "/quit":
		return true, true
	case userInput == "/stop" || userInput == "/s":
		a.console.Warning("No task running (use Esc during a task in TUI mode).")
		return true, false
	case userInput == "/c" || userInput == "/compact":
		if err := ctx.FullCompact(); err != nil {
			a.console.Error(err.Error())
		} else if err := (session.File{Path: ctxFile}).Save(ctx.Messages); err != nil {
			a.console.Error("save session: " + err.Error())
		} else {
			a.console.Success("Full compact success.")
		}
		return true, false
	case userInput == "/n" || userInput == "/new":
		if _, err := (session.File{Path: ctxFile}).Backup(); err != nil {
			a.console.Error("back up session: " + err.Error())
			return true, false
		}
		ctx.Clear()
		ctx.ClearRuntimeInjections()
		ctx.AppendSystem(systemPrompt)
		if err := (session.File{Path: ctxFile}).Save(ctx.Messages); err != nil {
			a.console.Error("save session: " + err.Error())
			return true, false
		}
		a.console.Success("New session created.")
		return true, false
	case userInput == "/h" || userInput == "/help":
		a.helper()
		return true, false
	case strings.HasPrefix(userInput, "/g") || strings.HasPrefix(userInput, "/goal"):
		a.console.Warning("/goal is deprecated. Use /loop <goal> instead.")
		return true, false
	case userInput == "/devflow" || strings.HasPrefix(userInput, "/devflow ") ||
		userInput == "/df" || strings.HasPrefix(userInput, "/df "):
		req, ok := parseDevflowRequest(userInput)
		if !ok {
			a.console.Error("Usage: /df <goal> | /df --workflow path.yaml <goal> | /df resume <threadID> | /df list | /df --no-push <goal>")
			return true, false
		}
		if req.List {
			a.console.Success("🎯 DevFlow checkpoints")
		} else if req.ResumeThreadID != "" {
			a.console.Success("🎯 DevFlow resume: " + req.ResumeThreadID)
		} else {
			a.console.Success("🎯 DevFlow: " + req.Goal)
		}
		if !a.console.TUIMode() {
			a.runDevFlowEngine(context.Background(), req)
		}
		return true, false
	case userInput == "/supervise" || strings.HasPrefix(userInput, "/supervise ") ||
		userInput == "/sv" || strings.HasPrefix(userInput, "/sv "):
		req, ok := parseSuperviseRequest(userInput)
		if !ok {
			a.console.Error("Usage: /sv <goal> | /sv resume <threadID> | /sv list")
			return true, false
		}
		if req.List {
			a.console.Success("🎯 Supervise checkpoints")
		} else if req.ResumeThreadID != "" {
			a.console.Success("🎯 Supervise resume: " + req.ResumeThreadID)
		} else {
			a.console.Success("🎯 Supervise: " + req.Goal)
		}
		if !a.console.TUIMode() {
			a.runSupervisorEngine(context.Background(), req, 8)
		}
		return true, false
	case userInput == "/loopg" || strings.HasPrefix(userInput, "/loopg ") ||
		userInput == "/lg" || strings.HasPrefix(userInput, "/lg "):
		goal, ok := parseGraphLoopGoal(userInput)
		if !ok {
			a.console.Error("Please input '/lg or /loopg <query>'")
			return true, false
		}
		a.console.Success("🎯 Graph Loop: " + goal)
		if !a.console.TUIMode() {
			a.runGraphLoopEngine(context.Background(), goal, 5)
		}
		return true, false
	case userInput == "/loop" || strings.HasPrefix(userInput, "/loop ") ||
		userInput == "/l" || strings.HasPrefix(userInput, "/l "):
		goal, ok := parseLoopGoal(userInput)
		if !ok {
			a.console.Error("Please input '/l or /loop <query>'")
			return true, false
		}
		a.console.Success("🎯 Loop: " + goal)
		if !a.console.TUIMode() {
			a.runLoopEngine(context.Background(), goal, 5)
		}
		return true, false
	}
	return false, false
}

// parseLoopGoal 解析 /loop 或 /l 命令的目标；格式不合法时 ok=false。
func parseLoopGoal(userInput string) (goal string, ok bool) {
	var rest string
	switch {
	case strings.HasPrefix(userInput, "/loop "):
		rest = userInput[6:]
	case userInput == "/loop":
		return "", false
	case strings.HasPrefix(userInput, "/l "):
		rest = userInput[3:]
	case userInput == "/l":
		return "", false
	default:
		return "", false
	}
	goal = strings.TrimSpace(rest)
	return goal, goal != ""
}

func (a *App) helper() {
	a.console.Text(i18n.T("cli.welcome"))
	a.console.Text(i18n.T("cli.help_intro"))
	for _, h := range i18n.HelpCommands {
		a.console.Text(fmt.Sprintf("  %-16s -- %s", h.Cmd, h.Desc()))
	}
}
