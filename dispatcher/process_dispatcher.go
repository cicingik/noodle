package dispatcher

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/event"
	"github.com/poteto/noodle/internal/filex"
	"github.com/poteto/noodle/skill"
	wt "github.com/poteto/noodle/worktree"
)

// ProcessDispatcherConfig configures a process dispatcher.
type ProcessDispatcherConfig struct {
	ProjectDir      string
	RuntimeDir      string
	NoodleBin       string
	SkillResolver   skill.Resolver
	ProviderConfigs ProviderConfigs
	RuntimeDefault  string // command template from config, empty = built-in
	RuntimeKind     string // runtime kind this dispatcher instance services
	Sink            SessionEventSink
}

// ProcessDispatcher dispatches provider sessions as direct child processes
// with bidirectional pipes. Replaces the tmux-based dispatcher.
type ProcessDispatcher struct {
	projectDir      string
	runtimeDir      string
	noodleBin       string
	skillResolver   skill.Resolver
	providerConfigs ProviderConfigs
	runtimeDefault  string
	runtimeKind     string
	sink            SessionEventSink
}

func NewProcessDispatcher(config ProcessDispatcherConfig) *ProcessDispatcher {
	return &ProcessDispatcher{
		projectDir:      strings.TrimSpace(config.ProjectDir),
		runtimeDir:      strings.TrimSpace(config.RuntimeDir),
		noodleBin:       strings.TrimSpace(config.NoodleBin),
		skillResolver:   config.SkillResolver,
		providerConfigs: config.ProviderConfigs,
		runtimeDefault:  strings.TrimSpace(config.RuntimeDefault),
		runtimeKind:     NormalizeRuntime(config.RuntimeKind),
		sink:            config.Sink,
	}
}

func (d *ProcessDispatcher) Dispatch(ctx context.Context, req DispatchRequest) (Session, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	reqRuntime := strings.TrimSpace(req.Runtime)
	if reqRuntime == "" {
		reqRuntime = d.runtimeKind
	} else {
		reqRuntime = NormalizeRuntime(reqRuntime)
	}
	if reqRuntime != d.runtimeKind {
		return nil, fmt.Errorf("runtime %q not configured", reqRuntime)
	}
	req.Runtime = reqRuntime

	worktree, err := d.resolveWorktreeForDispatch(req)
	if err != nil {
		return nil, err
	}
	req.WorktreePath = worktree

	if d.runtimeDir == "" {
		return nil, fmt.Errorf("runtime directory not set")
	}

	sessionID, err := generateSessionID(req.Name)
	if err != nil {
		return nil, fmt.Errorf("generate session ID: %w", err)
	}

	sessionDir, promptPath, stampedPath, canonicalPath, stderrPath := sessionPaths(d.runtimeDir, sessionID)
	eventWriter, skillBundle, systemPrompt, composedPrompt, err := d.prepareSessionDir(sessionID, sessionDir, promptPath, req)
	if err != nil {
		return nil, err
	}

	controller, process, err := d.startSessionProcess(ctx, req, systemPrompt, composedPrompt, sessionID, sessionDir, stderrPath)
	if err != nil {
		return nil, err
	}

	session := newProcessSession(processSessionConfig{
		id:            sessionID,
		process:       process,
		eventWriter:   eventWriter,
		canonicalPath: canonicalPath,
		stampedPath:   stampedPath,
		prompt:        req.Prompt,
		provider:      req.Provider,
		warnings:      skillBundle.Warnings,
		controller:    controller,
		sink:          d.sink,
	})
	session.start(ctx)
	return session, nil
}

// resolveWorktreeForDispatch validates or resolves the worktree path for a
// dispatch request. Primary checkout is allowed when explicitly opted in;
// otherwise we require a linked worktree.
func (d *ProcessDispatcher) resolveWorktreeForDispatch(req DispatchRequest) (string, error) {
	if req.AllowPrimaryCheckout {
		path := strings.TrimSpace(req.WorktreePath)
		if path == "" {
			path = d.projectDir
		}
		if strings.TrimSpace(path) == "" {
			return "", fmt.Errorf("project directory not set")
		}
		return path, nil
	}
	validWorktree, err := wt.ValidateLinkedCheckout(req.WorktreePath)
	if err != nil {
		return "", fmt.Errorf("worktree enforcement: %w", err)
	}
	return validWorktree, nil
}

// prepareSessionDir creates the session directory, resolves skills, composes
// prompts, and writes prompt files. Returns all artifacts needed for process
// startup.
func (d *ProcessDispatcher) prepareSessionDir(
	sessionID, sessionDir, promptPath string, req DispatchRequest,
) (*event.EventWriter, loadedSkill, string, string, error) {
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		return nil, loadedSkill{}, "", "", fmt.Errorf("create session directory: %w", err)
	}
	eventWriter, err := event.NewEventWriter(d.runtimeDir, sessionID)
	if err != nil {
		return nil, loadedSkill{}, "", "", fmt.Errorf("create event writer: %w", err)
	}

	skillBundle, err := resolveSkillBundle(d.skillResolver, req)
	if err != nil {
		return nil, loadedSkill{}, "", "", err
	}

	preamble := buildSessionPreamble()
	systemPrompt, composedPrompt := composePrompts(req.Provider, req.Prompt, preamble, skillBundle.SystemPrompt)

	if _, err := writePromptFiles(sessionDir, promptPath, req.Prompt, composedPrompt); err != nil {
		return nil, loadedSkill{}, "", "", err
	}
	return eventWriter, skillBundle, systemPrompt, composedPrompt, nil
}

// startSessionProcess builds the command, starts the child process, configures
// the controller for stdin steering, drains stderr, and writes metadata.
func (d *ProcessDispatcher) startSessionProcess(
	ctx context.Context, req DispatchRequest,
	systemPrompt, composedPrompt, sessionID, sessionDir, stderrPath string,
) (*claudeController, *ProcessHandle, error) {
	cmd, err := d.buildCmd(req, systemPrompt)
	if err != nil {
		return nil, nil, fmt.Errorf("build command: %w", err)
	}
	cmd.Dir = req.WorktreePath
	cmd.Env = append(buildDispatchEnv(req), "NOODLE_SESSION_ID="+sessionID)

	process, err := StartProcess(cmd)
	if err != nil {
		return nil, nil, fmt.Errorf("start process: %w", err)
	}

	controller, err := d.configureStdin(ctx, process, req.Provider, composedPrompt)
	if err != nil {
		_ = process.ForceKill()
		return nil, nil, err
	}

	go drainToFile(process.Stderr(), stderrPath)

	if err := WriteProcessMetadata(sessionDir, sessionID, process.PID(), nowUTC()); err != nil {
		_ = process.ForceKill()
		return nil, nil, fmt.Errorf("write process metadata: %w", err)
	}
	if err := writeDispatchMetadata(d.runtimeDir, sessionID, req, nowUTC()); err != nil {
		_ = process.ForceKill()
		return nil, nil, fmt.Errorf("write spawn metadata: %w", err)
	}
	return controller, process, nil
}

// configureStdin sends the composed prompt on the process stdin.
// When the provider closes stdin, the prompt is written and stdin is closed.
// Otherwise the Claude controller keeps stdin open for steering and sends
// the prompt as the first stream-json user message.
func (d *ProcessDispatcher) configureStdin(
	ctx context.Context, process *ProcessHandle, provider, composedPrompt string,
) (*claudeController, error) {
	if knownAgentOrClaude(provider).StdinClose {
		go func() {
			_, _ = io.WriteString(process.Stdin(), composedPrompt)
			_ = process.Stdin().Close()
		}()
		return nil, nil
	}
	controller := newClaudeController(process.Stdin())
	if err := controller.SendMessage(ctx, composedPrompt); err != nil {
		return nil, fmt.Errorf("send initial prompt: %w", err)
	}
	return controller, nil
}

// buildCmd constructs an exec.Cmd for the provider. The stamp processor runs
// in-process via processSession.processStream, so no shell pipeline is needed.
func (d *ProcessDispatcher) buildCmd(req DispatchRequest, systemPrompt string) (*exec.Cmd, error) {
	runtimeCmd := strings.TrimSpace(d.runtimeDefault)
	if runtimeCmd != "" {
		return d.buildCustomRuntimeCmd(req, runtimeCmd)
	}

	agent := knownAgentOrClaude(req.Provider)
	argv, ok := agentArgvFuncs[agent.Name]
	if !ok {
		return nil, fmt.Errorf("argv not set for provider %q", agent.Name)
	}
	args := argv(req, systemPrompt)
	args = append(args, d.resolveExtraArgs(agent.Name)...)
	return exec.Command(d.resolveAgentBinary(agent.Name), args...), nil
}

// buildCustomRuntimeCmd handles user-provided runtime command templates.
func (d *ProcessDispatcher) buildCustomRuntimeCmd(req DispatchRequest, runtimeCmd string) (*exec.Cmd, error) {
	vars := map[string]string{
		"repo":   req.WorktreePath,
		"prompt": filepath.Join(d.runtimeDir, "sessions", req.Name, "input.txt"),
		"skill":  req.Skill,
		"brief":  filepath.Join(d.runtimeDir, "mise.json"),
	}
	resolved := resolveTemplateVars(runtimeCmd, vars)
	return exec.Command("sh", "-c", resolved), nil
}

func knownAgentOrClaude(provider string) config.Agent {
	if agent, ok := config.LookupAgent(provider); ok {
		return agent
	}
	agent, _ := config.LookupAgent("claude")
	return agent
}

func (d *ProcessDispatcher) resolveAgentBinary(provider string) string {
	agent := knownAgentOrClaude(provider)
	if path := strings.TrimSpace(d.providerConfigs.For(agent.Name).Path); path != "" {
		candidate := filepath.Join(filex.ExpandHome(path), agent.Binary)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return agent.Binary
}

func (d *ProcessDispatcher) resolveExtraArgs(provider string) []string {
	return d.providerConfigs.For(knownAgentOrClaude(provider).Name).Args
}

// drainToFile reads from r and writes to the named file.
func drainToFile(r io.ReadCloser, path string) {
	if r == nil || strings.TrimSpace(path) == "" {
		return
	}
	defer r.Close()
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = io.Copy(f, r)
}

// replaceFlag removes old from args and appends the replacement key-value pair.
func replaceFlag(args []string, old string, newKey, newVal string) []string {
	out := make([]string, 0, len(args)+1)
	for _, a := range args {
		if a != old {
			out = append(out, a)
		}
	}
	return append(out, newKey, newVal)
}

var _ Dispatcher = (*ProcessDispatcher)(nil)
