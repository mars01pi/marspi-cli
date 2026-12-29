package runtime

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/mars/marspi-cli/internal/config"
	"github.com/mars/marspi-cli/internal/events"
	"github.com/mars/marspi-cli/internal/filecontext"
	sessionfile "github.com/mars/marspi-cli/internal/session"
	"github.com/mars/marspi-core/agent"
	"github.com/mars/marspi-core/agentctx"
	"github.com/mars/marspi-core/console"
)

var (
	ErrBusy   = errors.New("session is busy")
	ErrClosed = errors.New("session is closed")
)

type Host interface {
	console.Reporter
	Success(string)
	PromptApply(string) bool
}

type Router interface {
	RouteContext(context.Context, string, string) error
}

type Options struct {
	Config       *config.Config
	Runner       *agent.Runner
	Host         Host
	Router       Router
	Path         string
	SystemPrompt string
}

type Outcome struct {
	Result agent.RunResult
	Err    error
}

type Session struct {
	cfg          *config.Config
	runner       *agent.Runner
	console      Host
	router       Router
	path         string
	systemPrompt string
	history      *agentctx.Manager
	events       events.Stream

	mu          sync.Mutex
	closed      bool
	active      *task
	approvalMu  sync.Mutex
	nextID      uint64
	pending     *approval
	releaseLock func()
}

type task struct {
	ctx         context.Context
	cancel      context.CancelFunc
	done        chan struct{}
	approvalErr error // guarded by Session.mu
}

func New(options Options) (*Session, error) {
	if options.Runner == nil || options.Host == nil || options.Config == nil {
		return nil, errors.New("runtime requires a runner, host and configuration")
	}
	session := &Session{
		cfg: options.Config, runner: options.Runner, console: options.Host,
		router: options.Router, path: options.Path, systemPrompt: options.SystemPrompt,
	}
	if session.runner.Events == nil {
		session.runner.Events = agent.NewEmitter()
	}
	if options.Path != "" {
		release, err := (sessionfile.File{Path: options.Path}).Lock()
		if err != nil {
			return nil, err
		}
		session.releaseLock = release
	}
	history, err := session.newSession(options.Path, options.SystemPrompt)
	if err != nil {
		if session.releaseLock != nil {
			session.releaseLock()
		}
		return nil, err
	}
	session.history = history
	return session, nil
}

func (session *Session) Subscribe(handler events.Handler) func() {
	return session.events.Subscribe(handler)
}

func (session *Session) Submit(parent context.Context, input string) (<-chan Outcome, error) {
	return session.submit(parent, input, true, nil)
}

// ProjectFiles lists candidates without reading their contents.
func (session *Session) ProjectFiles(ctx context.Context) ([]string, error) {
	return filecontext.List(ctx, session.cfg.ProjectRoot)
}

// SubmitWithFiles attaches only explicitly selected project paths for this task.
func (session *Session) SubmitWithFiles(parent context.Context, input string, paths []string) (<-chan Outcome, error) {
	return session.submit(parent, input, true, slices.Clone(paths))
}

func (session *Session) SubmitPrompt(parent context.Context, input string) (<-chan Outcome, error) {
	return session.submit(parent, input, false, nil)
}

func (session *Session) submit(parent context.Context, input string, commands bool, files []string) (<-chan Outcome, error) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed {
		return nil, ErrClosed
	}
	if session.active != nil {
		return nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(parent)
	current := &task{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	session.active = current
	result := make(chan Outcome, 1)
	go func() {
		session.events.Start()
		unsubscribe := session.runner.Events.Subscribe(func(event agent.Event) {
			session.events.Accept(ctx, event)
		})
		outcome := session.execute(ctx, input, commands, files)
		unsubscribe()
		session.events.Finish(outcome.Result, outcome.Err)
		cancel()
		session.mu.Lock()
		session.active = nil
		close(current.done)
		result <- outcome
		close(result)
		session.mu.Unlock()
	}()
	return result, nil
}

func (session *Session) execute(ctx context.Context, input string, commands bool, files []string) Outcome {
	if err := ctx.Err(); err != nil {
		return Outcome{Err: err}
	}
	if commands {
		if handled, err := session.command(ctx, input); handled {
			return Outcome{Err: err}
		}
	}
	attachment, err := filecontext.Load(ctx, session.cfg.ProjectRoot, files)
	if err != nil {
		return Outcome{Err: err}
	}
	if session.router != nil {
		if err := session.router.RouteContext(ctx, input, session.history.ToolFingerprint(10)); err != nil {
			return Outcome{Err: err}
		}
	}
	if attachment != "" {
		session.history.InjectUser(attachment)
	}
	prompt := input + ", Current date: " + time.Now().Format("2006-01-02 15:04:05")
	result, err := session.runSession(ctx, session.history, session.path, prompt)
	return Outcome{Result: result, Err: err}
}

func (session *Session) Cancel() bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.active == nil {
		return false
	}
	session.active.cancel()
	return true
}

func (session *Session) Close() {
	session.mu.Lock()
	session.closed = true
	active := session.active
	if active != nil {
		// As in Cancel, keep approvals serialized with cancellation.
		active.cancel()
	}
	session.mu.Unlock()
	if active != nil {
		<-active.done
	}
	session.mu.Lock()
	release := session.releaseLock
	session.releaseLock = nil
	session.mu.Unlock()
	if release != nil {
		release()
	}
}
