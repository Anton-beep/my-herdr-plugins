// Package spawnagent implements the spawn_agent action, which opens a Herdr
// tab in a labeled workspace and starts an agent with a rendered prompt.
package spawnagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/prompt"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/render"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentorigin"
)

const actionName = "spawn_agent"

const maxAgentNameLength = 32

var agentNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// Params configures one spawn_agent invocation.
type Params struct {
	Workspace  string `json:"workspace"`
	Cwd        string `json:"cwd"`
	AgentKind  string `json:"agent_kind"`
	AgentName  string `json:"agent_name"`
	PromptFile string `json:"prompt_file"`
}

// Action spawns a Herdr agent in a workspace and tab matching its params.
type Action struct {
	client  *herdr.Client
	prompts *prompt.Store
	origins *agentorigin.Store
	Logger  *log.Logger
}

// New returns a spawn_agent action backed by client, prompts, and an optional
// origin store.
func New(client *herdr.Client, prompts *prompt.Store, origins *agentorigin.Store) *Action {
	return &Action{client: client, prompts: prompts, origins: origins}
}

// Name returns the registry name of the action.
func (a *Action) Name() string {
	return actionName
}

// Validate checks the configured params and prompt file without rendering
// event fields.
func (a *Action) Validate(params json.RawMessage) error {
	p, err := decodeParams(params)
	if err != nil {
		return fmt.Errorf("validate %s params: %w", actionName, err)
	}
	if _, err := compileParams(p); err != nil {
		return fmt.Errorf("validate %s params: %w", actionName, err)
	}
	if _, err := a.prompts.Load(p.PromptFile); err != nil {
		return fmt.Errorf("validate %s params: %w", actionName, err)
	}
	return nil
}

// Prepare renders params and the prompt file for req's event, validating the
// result before any Herdr side effect.
func (a *Action) Prepare(req action.Request) (action.Prepared, error) {
	p, err := decodeParams(req.Params)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: %w", actionName, err)
	}
	compiled, err := compileParams(p)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: %w", actionName, err)
	}

	fields := req.Event.Fields

	workspace, err := compiled.workspace.Render(fields)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: render workspace: %w", actionName, err)
	}
	cwd, err := compiled.cwd.Render(fields)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: render cwd: %w", actionName, err)
	}
	agentKind, err := compiled.agentKind.Render(fields)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: render agent_kind: %w", actionName, err)
	}
	if strings.TrimSpace(workspace) == "" {
		return nil, fmt.Errorf("prepare %s: rendered workspace is empty", actionName)
	}
	if strings.TrimSpace(cwd) == "" {
		return nil, fmt.Errorf("prepare %s: rendered cwd is empty", actionName)
	}
	if strings.TrimSpace(agentKind) == "" {
		return nil, fmt.Errorf("prepare %s: rendered agent_kind is empty", actionName)
	}

	if !filepath.IsAbs(cwd) {
		return nil, fmt.Errorf("prepare %s: rendered cwd %q is not absolute", actionName, cwd)
	}
	info, err := os.Stat(cwd)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: rendered cwd %q: %w", actionName, cwd, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("prepare %s: rendered cwd %q is not a directory", actionName, cwd)
	}

	promptTemplate, err := a.prompts.Load(p.PromptFile)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: %w", actionName, err)
	}
	renderedPrompt, err := promptTemplate.Render(fields)
	if err != nil {
		return nil, fmt.Errorf("prepare %s: render prompt file %q: %w", actionName, p.PromptFile, err)
	}
	if strings.TrimSpace(renderedPrompt) == "" {
		return nil, fmt.Errorf("prepare %s: prompt file %q rendered an empty prompt", actionName, p.PromptFile)
	}

	var agentName string
	if compiled.agentName != nil {
		agentName, err = compiled.agentName.Render(fields)
		if err != nil {
			return nil, fmt.Errorf("prepare %s: render agent_name: %w", actionName, err)
		}
	} else {
		agentName, err = defaultAgentName(fields)
		if err != nil {
			return nil, fmt.Errorf("prepare %s: %w", actionName, err)
		}
	}
	if !agentNamePattern.MatchString(agentName) {
		return nil, fmt.Errorf("prepare %s: agent_name %q must match %s", actionName, agentName, agentNamePattern.String())
	}

	return prepared{
		workspace: workspace,
		cwd:       cwd,
		agentKind: agentKind,
		agentName: agentName,
		prompt:    renderedPrompt,
		origin:    originFromEvent(req.Event),
	}, nil
}

// Execute performs the Herdr calls for a value returned by Prepare.
func (a *Action) Execute(ctx context.Context, preparedValue action.Prepared) error {
	p, ok := preparedValue.(prepared)
	if !ok {
		return fmt.Errorf("execute %s: unexpected prepared type %T", actionName, preparedValue)
	}

	agents, err := a.client.ListAgents(ctx)
	if err != nil {
		return fmt.Errorf("execute %s: %w", actionName, err)
	}
	liveNames := make(map[string]bool, len(agents))
	for _, agent := range agents {
		if agent.Name != "" {
			liveNames[agent.Name] = true
		}
	}
	agentName := freeAgentName(p.agentName, liveNames)

	workspaces, err := a.client.ListWorkspaces(ctx)
	if err != nil {
		return fmt.Errorf("execute %s: %w", actionName, err)
	}
	matches := make([]herdr.Workspace, 0, 1)
	for _, workspace := range workspaces {
		if workspace.Label == p.workspace {
			matches = append(matches, workspace)
		}
	}

	var workspaceID string
	switch len(matches) {
	case 0:
		created, err := a.client.CreateWorkspace(ctx, p.workspace, p.cwd)
		if err != nil {
			return fmt.Errorf("execute %s: %w", actionName, err)
		}
		workspaceID = created.ID
	case 1:
		workspaceID = matches[0].ID
	default:
		return fmt.Errorf("execute %s: ambiguous workspace label %q: %d workspaces match", actionName, p.workspace, len(matches))
	}

	paneID, err := a.client.CreateTab(ctx, workspaceID, p.cwd)
	if err != nil {
		return fmt.Errorf("execute %s: %w", actionName, err)
	}
	if err := a.client.StartAgent(ctx, agentName, p.agentKind, paneID); err != nil {
		return fmt.Errorf("execute %s: %w", actionName, err)
	}
	if err := a.client.PromptAgent(ctx, agentName, p.prompt); err != nil {
		return fmt.Errorf("execute %s: %w", actionName, err)
	}
	if a.origins != nil {
		origin := p.origin
		origin.PaneID = paneID
		origin.Agent = agentName
		if err := a.origins.Put(origin); err != nil {
			a.logger().Printf("record agent origin: %v", err)
		}
	}
	return nil
}

type prepared struct {
	workspace string
	cwd       string
	agentKind string
	agentName string
	prompt    string
	origin    agentorigin.Origin
}

type compiledParams struct {
	workspace *render.Template
	cwd       *render.Template
	agentKind *render.Template
	agentName *render.Template
}

func (a *Action) logger() *log.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return log.Default()
}

func originFromEvent(ev event.Event) agentorigin.Origin {
	return agentorigin.Origin{
		Source:      strings.TrimSpace(ev.Source),
		Kind:        strings.TrimSpace(ev.Kind),
		EventID:     strings.TrimSpace(ev.ID),
		AlertName:   stringField(ev.Fields, "labels", "alertname"),
		Severity:    stringField(ev.Fields, "labels", "severity"),
		Summary:     stringField(ev.Fields, "annotations", "summary"),
		Fingerprint: stringField(ev.Fields, "fingerprint"),
		StartsAt:    stringField(ev.Fields, "startsAt"),
	}
}

func stringField(fields map[string]any, path ...string) string {
	var current any = fields
	for _, key := range path {
		switch node := current.(type) {
		case map[string]any:
			value, ok := node[key]
			if !ok {
				return ""
			}
			current = value
		case map[string]string:
			value, ok := node[key]
			if !ok {
				return ""
			}
			current = value
		default:
			return ""
		}
	}
	value, _ := current.(string)
	return strings.TrimSpace(value)
}

func decodeParams(raw json.RawMessage) (Params, error) {
	var p Params
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return Params{}, fmt.Errorf("params are empty")
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Params{}, fmt.Errorf("decode params: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return Params{}, fmt.Errorf("decode params: unexpected trailing JSON data")
		}
		return Params{}, fmt.Errorf("decode params: %w", err)
	}

	if strings.TrimSpace(p.Workspace) == "" {
		return Params{}, fmt.Errorf("missing required param %q", "workspace")
	}
	if strings.TrimSpace(p.Cwd) == "" {
		return Params{}, fmt.Errorf("missing required param %q", "cwd")
	}
	if strings.TrimSpace(p.AgentKind) == "" {
		return Params{}, fmt.Errorf("missing required param %q", "agent_kind")
	}
	if strings.TrimSpace(p.PromptFile) == "" {
		return Params{}, fmt.Errorf("missing required param %q", "prompt_file")
	}
	return p, nil
}

func compileParams(p Params) (compiledParams, error) {
	var compiled compiledParams
	var err error

	compiled.workspace, err = render.Compile(actionName+" workspace", p.Workspace)
	if err != nil {
		return compiledParams{}, fmt.Errorf("compile workspace template: %w", err)
	}
	compiled.cwd, err = render.Compile(actionName+" cwd", p.Cwd)
	if err != nil {
		return compiledParams{}, fmt.Errorf("compile cwd template: %w", err)
	}
	compiled.agentKind, err = render.Compile(actionName+" agent_kind", p.AgentKind)
	if err != nil {
		return compiledParams{}, fmt.Errorf("compile agent_kind template: %w", err)
	}
	if p.AgentName != "" {
		compiled.agentName, err = render.Compile(actionName+" agent_name", p.AgentName)
		if err != nil {
			return compiledParams{}, fmt.Errorf("compile agent_name template: %w", err)
		}
	}
	return compiled, nil
}

func defaultAgentName(fields map[string]any) (string, error) {
	fingerprint, ok := fields["fingerprint"].(string)
	if !ok || strings.TrimSpace(fingerprint) == "" {
		return "", fmt.Errorf("default agent_name: event field %q is missing or not a string", "fingerprint")
	}
	startsAtRaw, ok := fields["startsAt"].(string)
	if !ok || strings.TrimSpace(startsAtRaw) == "" {
		return "", fmt.Errorf("default agent_name: event field %q is missing or not a string", "startsAt")
	}
	startsAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(startsAtRaw))
	if err != nil {
		return "", fmt.Errorf("default agent_name: event field %q: %w", "startsAt", err)
	}
	normalizedStartsAt := startsAt.UTC().Format(time.RFC3339Nano)

	sum := sha256.Sum256([]byte(normalizedStartsAt))
	hash := hex.EncodeToString(sum[:])[:6]

	prefix := fingerprint
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}
	return fmt.Sprintf("alert-%s-%s", prefix, hash), nil
}

func freeAgentName(base string, live map[string]bool) string {
	if !live[base] {
		return base
	}
	for i := 2; ; i++ {
		suffix := fmt.Sprintf("-%d", i)
		prefixLen := maxAgentNameLength - len(suffix)
		prefix := base
		if len(prefix) > prefixLen {
			prefix = prefix[:prefixLen]
		}
		candidate := prefix + suffix
		if !live[candidate] {
			return candidate
		}
	}
}
