package spawnagent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/prompt"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentorigin"
)

type fakeResponse struct {
	stdout string
	stderr string
	exit   int
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func newFakeHerdr(t *testing.T, responses map[string]fakeResponse) (bin, logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "invocations.log")
	bin = filepath.Join(dir, "herdr")

	commands := make([]string, 0, len(responses))
	for command := range responses {
		commands = append(commands, command)
	}
	sort.Strings(commands)

	var script strings.Builder
	script.WriteString("#!/bin/sh\n")
	script.WriteString("log=" + shellQuote(logPath) + "\n")
	script.WriteString("for arg in \"$@\"; do printf '%s\\037' \"$arg\" >> \"$log\"; done\n")
	script.WriteString("printf '\\036' >> \"$log\"\n")
	script.WriteString("case \"$1 $2\" in\n")
	for _, command := range commands {
		resp := responses[command]
		script.WriteString("  " + shellQuote(command) + ")\n")
		if resp.stdout != "" {
			script.WriteString("    printf '%s' " + shellQuote(resp.stdout) + "\n")
		}
		if resp.stderr != "" {
			script.WriteString("    printf '%s' " + shellQuote(resp.stderr) + " >&2\n")
		}
		script.WriteString(fmt.Sprintf("    exit %d\n", resp.exit))
		script.WriteString("    ;;\n")
	}
	script.WriteString("  *) printf 'unexpected herdr call: %s\\n' \"$*\" >&2; exit 2 ;;\n")
	script.WriteString("esac\n")

	if err := os.WriteFile(bin, []byte(script.String()), 0o755); err != nil {
		t.Fatalf("write fake herdr: %v", err)
	}
	return bin, logPath
}

func readHerdrCalls(t *testing.T, logPath string) [][]string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("read fake herdr log: %v", err)
	}
	if len(data) == 0 {
		return nil
	}

	records := strings.Split(string(data), "\x1e")
	calls := make([][]string, 0, len(records))
	for _, record := range records {
		if record == "" {
			continue
		}
		record = strings.TrimSuffix(record, "\x1f")
		calls = append(calls, strings.Split(record, "\x1f"))
	}
	return calls
}

func assertHerdrCalls(t *testing.T, got, want [][]string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("herdr calls = %#v, want %#v", got, want)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create directory for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func defaultEvent() event.Event {
	return event.Event{
		Source: "grafana",
		Kind:   "alert.firing",
		ID:     "c6eadffa33fcdf37:2026-01-02T03:04:05Z",
		Fields: map[string]any{
			"labels":       map[string]string{"alertname": "High CPU"},
			"annotations":  map[string]string{},
			"fingerprint":  "c6eadffa33fcdf37",
			"startsAt":     "2026-01-02T03:04:05Z",
			"dashboardURL": "",
		},
	}
}

func baseParams(cwd string) Params {
	return Params{
		Workspace:  "infra",
		Cwd:        cwd,
		AgentKind:  "pi",
		PromptFile: "investigate.md",
	}
}

func mustMarshal(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	return data
}

func expectedDefaultAgentName(fingerprint, startsAt string) string {
	sum := sha256.Sum256([]byte(startsAt))
	return "alert-" + fingerprint[:8] + "-" + hex.EncodeToString(sum[:])[:6]
}

func prepareForTest(t *testing.T, a *Action, params Params) action.Prepared {
	t.Helper()
	raw := mustMarshal(t, params)
	if err := a.Validate(raw); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	prepared, err := a.Prepare(action.Request{Event: defaultEvent(), Params: raw})
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	return prepared
}

const (
	successAgentList     = `{"id":"cli:agent:list","result":{"type":"agent_list","agents":[]}}`
	successWorkspaceList = `{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"infra"}]}}`
	successTabCreate     = `{"id":"cli:tab:create","result":{"type":"tab_created","root_pane":{"pane_id":"w1:p1"}}}`
	successStart         = `{"id":"cli:agent:start","result":{"type":"agent_started"}}`
	successPrompt        = `{"id":"cli:agent:prompt","result":{"type":"agent_prompted"}}`
)

func TestValidateRejectsMissingAndUnknownParams(t *testing.T) {
	root := t.TempDir()
	promptsDir := filepath.Join(root, "prompts")
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")
	writeFile(t, filepath.Join(root, "escape.md"), "escaped prompt")

	a := New(herdr.NewClient("herdr-does-not-exist"), prompt.NewStore(promptsDir), nil)

	cases := []struct {
		name       string
		params     string
		wantSubstr string
	}{
		{
			name:       "missing workspace",
			params:     `{"cwd":"/tmp","agent_kind":"pi","prompt_file":"investigate.md"}`,
			wantSubstr: "workspace",
		},
		{
			name:       "missing cwd",
			params:     `{"workspace":"infra","agent_kind":"pi","prompt_file":"investigate.md"}`,
			wantSubstr: "cwd",
		},
		{
			name:       "missing agent_kind",
			params:     `{"workspace":"infra","cwd":"/tmp","prompt_file":"investigate.md"}`,
			wantSubstr: "agent_kind",
		},
		{
			name:       "missing prompt_file param",
			params:     `{"workspace":"infra","cwd":"/tmp","agent_kind":"pi"}`,
			wantSubstr: "prompt_file",
		},
		{
			name:       "empty workspace",
			params:     `{"workspace":"","cwd":"/tmp","agent_kind":"pi","prompt_file":"investigate.md"}`,
			wantSubstr: "workspace",
		},
		{
			name:       "unknown json key",
			params:     `{"workspace":"infra","cwd":"/tmp","agent_kind":"pi","prompt_file":"investigate.md","extra":"x"}`,
			wantSubstr: "extra",
		},
		{
			name:       "trailing json",
			params:     `{"workspace":"infra","cwd":"/tmp","agent_kind":"pi","prompt_file":"investigate.md"} {}`,
			wantSubstr: "trailing",
		},
		{
			name:       "missing prompt file on disk",
			params:     `{"workspace":"infra","cwd":"/tmp","agent_kind":"pi","prompt_file":"missing.md"}`,
			wantSubstr: "missing.md",
		},
		{
			name:       "prompt path traversal",
			params:     `{"workspace":"infra","cwd":"/tmp","agent_kind":"pi","prompt_file":"../escape.md"}`,
			wantSubstr: "escapes",
		},
		{
			name:       "bad workspace template",
			params:     `{"workspace":"{{ .labels.","cwd":"/tmp","agent_kind":"pi","prompt_file":"investigate.md"}`,
			wantSubstr: "workspace",
		},
		{
			name:       "bad agent_name template",
			params:     `{"workspace":"infra","cwd":"/tmp","agent_kind":"pi","agent_name":"{{ .labels.","prompt_file":"investigate.md"}`,
			wantSubstr: "agent_name",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := a.Validate(json.RawMessage(tc.params))
			if err == nil {
				t.Fatal("Validate() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("Validate() error = %q, want substring %q", err, tc.wantSubstr)
			}
		})
	}

	if err := a.Validate(mustMarshal(t, baseParams(t.TempDir()))); err != nil {
		t.Fatalf("Validate(valid params) error = %v", err)
	}
}

func TestPrepareRendersTemplatesAndDefaultAgentName(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"),
		"Investigate {{ .labels.alertname }} zone={{ .labels.zone }} url={{ .dashboardURL }}")

	a := New(herdr.NewClient("herdr-does-not-exist"), prompt.NewStore(promptsDir), nil)
	if a.Name() != "spawn_agent" {
		t.Fatalf("Name() = %q, want %q", a.Name(), "spawn_agent")
	}

	paramsRaw := mustMarshal(t, baseParams(cwd))
	if err := a.Validate(paramsRaw); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	preparedValue, err := a.Prepare(action.Request{Event: defaultEvent(), Params: paramsRaw})
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	p, ok := preparedValue.(prepared)
	if !ok {
		t.Fatalf("Prepare() returned %T, want spawnagent.prepared", preparedValue)
	}
	if p.workspace != "infra" {
		t.Errorf("prepared.workspace = %q, want %q", p.workspace, "infra")
	}
	if p.cwd != cwd {
		t.Errorf("prepared.cwd = %q, want %q", p.cwd, cwd)
	}
	if p.agentKind != "pi" {
		t.Errorf("prepared.agentKind = %q, want %q", p.agentKind, "pi")
	}
	if wantPrompt := "Investigate High CPU zone= url="; p.prompt != wantPrompt {
		t.Errorf("prepared.prompt = %q, want %q", p.prompt, wantPrompt)
	}

	namePattern := regexp.MustCompile(`^alert-c6eadffa-[0-9a-f]{6}$`)
	if !namePattern.MatchString(p.agentName) {
		t.Errorf("prepared.agentName = %q, want match %s", p.agentName, namePattern)
	}
	if len(p.agentName) > 32 {
		t.Errorf("len(prepared.agentName) = %d, want <= 32", len(p.agentName))
	}
	if wantName := expectedDefaultAgentName("c6eadffa33fcdf37", "2026-01-02T03:04:05Z"); p.agentName != wantName {
		t.Errorf("prepared.agentName = %q, want %q", p.agentName, wantName)
	}
	if p.agentName != "alert-c6eadffa-f5edb4" {
		t.Errorf("prepared.agentName = %q, want documented example %q", p.agentName, "alert-c6eadffa-f5edb4")
	}

	t.Run("renders explicit agent_name template", func(t *testing.T) {
		params := baseParams(cwd)
		params.AgentName = "{{ .fingerprint }}"
		preparedValue, err := a.Prepare(action.Request{Event: defaultEvent(), Params: mustMarshal(t, params)})
		if err != nil {
			t.Fatalf("Prepare() error = %v", err)
		}
		p, ok := preparedValue.(prepared)
		if !ok {
			t.Fatalf("Prepare() returned %T, want spawnagent.prepared", preparedValue)
		}
		if p.agentName != "c6eadffa33fcdf37" {
			t.Errorf("prepared.agentName = %q, want %q", p.agentName, "c6eadffa33fcdf37")
		}
	})
}

func TestPrepareRejectsMissingCwdAndBadTemplateBeforeHerdr(t *testing.T) {
	validCwd := t.TempDir()
	fileCwd := filepath.Join(validCwd, "not-a-dir")
	writeFile(t, fileCwd, "file")

	cases := []struct {
		name          string
		promptContent string
		params        func() Params
		wantSubstr    string
		forbid        string
	}{
		{
			name:          "nonexistent cwd",
			promptContent: "Investigate {{ .labels.alertname }}",
			params: func() Params {
				return baseParams(filepath.Join(validCwd, "missing"))
			},
			wantSubstr: "missing",
		},
		{
			name:          "cwd is file",
			promptContent: "Investigate {{ .labels.alertname }}",
			params: func() Params {
				return baseParams(fileCwd)
			},
			wantSubstr: "not a directory",
		},
		{
			name:          "relative cwd",
			promptContent: "Investigate {{ .labels.alertname }}",
			params: func() Params {
				return baseParams("relative/cwd")
			},
			wantSubstr: "absolute",
		},
		{
			name:          "unknown top-level field in workspace param",
			promptContent: "Investigate {{ .labels.alertname }}",
			params: func() Params {
				p := baseParams(validCwd)
				p.Workspace = "{{ .bogus }}"
				return p
			},
			wantSubstr: "bogus",
		},
		{
			name:          "unknown top-level field in prompt file",
			promptContent: "Secret prompt {{ .bogus }}",
			params: func() Params {
				return baseParams(validCwd)
			},
			wantSubstr: "bogus",
			forbid:     "Secret prompt",
		},
		{
			name:          "malformed prompt template",
			promptContent: "Malformed {{ .labels.",
			params: func() Params {
				return baseParams(validCwd)
			},
			wantSubstr: "investigate.md",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			promptsDir := t.TempDir()
			writeFile(t, filepath.Join(promptsDir, "investigate.md"), tc.promptContent)
			bin, logPath := newFakeHerdr(t, nil)
			a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), nil)

			_, err := a.Prepare(action.Request{
				Event:  defaultEvent(),
				Params: mustMarshal(t, tc.params()),
			})
			if err == nil {
				t.Fatal("Prepare() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("Prepare() error = %q, want substring %q", err, tc.wantSubstr)
			}
			if tc.forbid != "" && strings.Contains(err.Error(), tc.forbid) {
				t.Errorf("Prepare() error = %q, must not contain %q", err, tc.forbid)
			}
			if calls := readHerdrCalls(t, logPath); len(calls) != 0 {
				t.Errorf("Prepare() invoked herdr: %#v", calls)
			}
		})
	}
}

func TestPrepareRejectsInvalidAgentName(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")
	a := New(herdr.NewClient("herdr-does-not-exist"), prompt.NewStore(promptsDir), nil)

	cases := []struct {
		name      string
		agentName string
	}{
		{name: "uppercase and space", agentName: "Alert High CPU"},
		{name: "starts with digit", agentName: "1alert"},
		{name: "too long", agentName: "a" + strings.Repeat("b", 32)},
		{name: "renders empty from missing label", agentName: "{{ .labels.zone }}"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := baseParams(cwd)
			params.AgentName = tc.agentName
			_, err := a.Prepare(action.Request{
				Event:  defaultEvent(),
				Params: mustMarshal(t, params),
			})
			if err == nil {
				t.Fatal("Prepare() error = nil, want error")
			}
			if !strings.Contains(err.Error(), "agent_name") {
				t.Errorf("Prepare() error = %q, want substring %q", err, "agent_name")
			}
		})
	}
}

func TestExecuteReusesExistingWorkspaceAndCreatesTab(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")

	baseName := expectedDefaultAgentName("c6eadffa33fcdf37", "2026-01-02T03:04:05Z")
	bin, logPath := newFakeHerdr(t, map[string]fakeResponse{
		"agent list": {
			stdout: fmt.Sprintf(`{"id":"cli:agent:list","result":{"type":"agent_list","agents":[{"name":%q,"agent":"pi"},{"agent":"claude"}]}}`, baseName),
		},
		"workspace list": {
			stdout: `{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"infra"}]}}`,
		},
		"tab create": {
			stdout: `{"id":"cli:tab:create","result":{"type":"tab_created","root_pane":{"pane_id":"w1:p9"}}}`,
		},
		"agent start":  {stdout: successStart},
		"agent prompt": {stdout: successPrompt},
	})
	a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), nil)

	if err := a.Execute(context.Background(), prepareForTest(t, a, baseParams(cwd))); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	wantCalls := [][]string{
		{"agent", "list"},
		{"workspace", "list"},
		{"tab", "create", "--workspace", "w1", "--cwd", cwd, "--no-focus"},
		{"agent", "start", baseName + "-2", "--kind", "pi", "--pane", "w1:p9"},
		{"agent", "prompt", baseName + "-2", "Investigate High CPU"},
	}
	assertHerdrCalls(t, readHerdrCalls(t, logPath), wantCalls)
}

func TestExecuteCreatesMissingWorkspace(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")

	baseName := expectedDefaultAgentName("c6eadffa33fcdf37", "2026-01-02T03:04:05Z")
	bin, logPath := newFakeHerdr(t, map[string]fakeResponse{
		"agent list": {stdout: successAgentList},
		"workspace list": {
			stdout: `{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[]}}`,
		},
		"workspace create": {
			stdout: `{"id":"cli:workspace:create","result":{"type":"workspace_created","workspace":{"workspace_id":"w2","label":"infra"}}}`,
		},
		"tab create": {
			stdout: `{"id":"cli:tab:create","result":{"type":"tab_created","root_pane":{"pane_id":"w2:p1"}}}`,
		},
		"agent start":  {stdout: successStart},
		"agent prompt": {stdout: successPrompt},
	})
	a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), nil)

	if err := a.Execute(context.Background(), prepareForTest(t, a, baseParams(cwd))); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	wantCalls := [][]string{
		{"agent", "list"},
		{"workspace", "list"},
		{"workspace", "create", "--cwd", cwd, "--label", "infra", "--no-focus"},
		{"tab", "create", "--workspace", "w2", "--cwd", cwd, "--no-focus"},
		{"agent", "start", baseName, "--kind", "pi", "--pane", "w2:p1"},
		{"agent", "prompt", baseName, "Investigate High CPU"},
	}
	assertHerdrCalls(t, readHerdrCalls(t, logPath), wantCalls)
}

func TestExecuteAmbiguousWorkspaceFails(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")

	bin, logPath := newFakeHerdr(t, map[string]fakeResponse{
		"agent list": {stdout: successAgentList},
		"workspace list": {
			stdout: `{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"infra"},{"workspace_id":"w2","label":"infra"}]}}`,
		},
	})
	a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), nil)

	err := a.Execute(context.Background(), prepareForTest(t, a, baseParams(cwd)))
	if err == nil {
		t.Fatal("Execute() error = nil, want ambiguous workspace error")
	}
	if !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("Execute() error = %q, want substring %q", err, "ambiguous")
	}
	if !strings.Contains(err.Error(), "infra") {
		t.Errorf("Execute() error = %q, want workspace label", err)
	}
	assertHerdrCalls(t, readHerdrCalls(t, logPath), [][]string{
		{"agent", "list"},
		{"workspace", "list"},
	})
}

func TestExecutePropagatesServerNotRunning(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"),
		"Investigate {{ .labels.alertname }} SENTINEL_PROMPT_TEXT")
	renderedPrompt := "Investigate High CPU SENTINEL_PROMPT_TEXT"

	serverDown := func(id string) fakeResponse {
		return fakeResponse{
			stderr: fmt.Sprintf(`{"id":%q,"error":{"code":"server_not_running","message":"default session is not running"}}`, id),
			exit:   1,
		}
	}

	cases := []struct {
		name      string
		responses map[string]fakeResponse
		wantCalls int
	}{
		{
			name: "list agents",
			responses: map[string]fakeResponse{
				"agent list": serverDown("cli:agent:list"),
			},
			wantCalls: 1,
		},
		{
			name: "start agent",
			responses: map[string]fakeResponse{
				"agent list":     {stdout: successAgentList},
				"workspace list": {stdout: successWorkspaceList},
				"tab create":     {stdout: successTabCreate},
				"agent start":    serverDown("cli:agent:start"),
			},
			wantCalls: 4,
		},
		{
			name: "prompt agent",
			responses: map[string]fakeResponse{
				"agent list":     {stdout: successAgentList},
				"workspace list": {stdout: successWorkspaceList},
				"tab create":     {stdout: successTabCreate},
				"agent start":    {stdout: successStart},
				"agent prompt":   serverDown("cli:agent:prompt"),
			},
			wantCalls: 5,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, logPath := newFakeHerdr(t, tc.responses)
			a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), nil)
			prepared := prepareForTest(t, a, baseParams(cwd))

			err := a.Execute(context.Background(), prepared)
			if err == nil {
				t.Fatal("Execute() error = nil, want error")
			}
			if !errors.Is(err, herdr.ErrServerNotRunning) {
				t.Errorf("errors.Is(err, herdr.ErrServerNotRunning) = false, err = %v", err)
			}
			if strings.Contains(err.Error(), "SENTINEL_PROMPT_TEXT") || strings.Contains(err.Error(), renderedPrompt) {
				t.Errorf("Execute() error = %q, must not contain prompt text", err)
			}
			calls := readHerdrCalls(t, logPath)
			if len(calls) != tc.wantCalls {
				t.Errorf("len(herdr calls) = %d, want %d (calls: %#v)", len(calls), tc.wantCalls, calls)
			}
		})
	}
}

func TestExecuteTruncatesLongAgentNameForCollisionSuffix(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")

	base := "a" + strings.Repeat("b", 31)
	if len(base) != 32 {
		t.Fatalf("len(base) = %d, want 32", len(base))
	}
	liveNames := []string{base}
	for i := 2; i <= 9; i++ {
		liveNames = append(liveNames, base[:30]+fmt.Sprintf("-%d", i))
	}
	agentEntries := make([]string, 0, len(liveNames))
	for _, name := range liveNames {
		agentEntries = append(agentEntries, fmt.Sprintf(`{"name":%q,"agent":"pi"}`, name))
	}
	agentListJSON := fmt.Sprintf(`{"id":"cli:agent:list","result":{"type":"agent_list","agents":[%s]}}`, strings.Join(agentEntries, ","))

	bin, logPath := newFakeHerdr(t, map[string]fakeResponse{
		"agent list":     {stdout: agentListJSON},
		"workspace list": {stdout: successWorkspaceList},
		"tab create":     {stdout: successTabCreate},
		"agent start":    {stdout: successStart},
		"agent prompt":   {stdout: successPrompt},
	})
	a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), nil)
	params := baseParams(cwd)
	params.AgentName = base
	if err := a.Execute(context.Background(), prepareForTest(t, a, params)); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	wantName := base[:29] + "-10"
	if len(wantName) != 32 {
		t.Fatalf("len(wantName) = %d, want 32", len(wantName))
	}
	wantCalls := [][]string{
		{"agent", "list"},
		{"workspace", "list"},
		{"tab", "create", "--workspace", "w1", "--cwd", cwd, "--no-focus"},
		{"agent", "start", wantName, "--kind", "pi", "--pane", "w1:p1"},
		{"agent", "prompt", wantName, "Investigate High CPU"},
	}
	assertHerdrCalls(t, readHerdrCalls(t, logPath), wantCalls)
}

func originTestEvent() event.Event {
	return event.Event{
		Source: "grafana",
		Kind:   "alert.firing",
		ID:     "c6eadffa33fcdf37:2026-01-02T03:04:05Z",
		Fields: map[string]any{
			"labels":      map[string]string{"alertname": " High CPU ", "severity": " critical "},
			"annotations": map[string]string{"summary": " CPU usage above 95% "},
			"fingerprint": "c6eadffa33fcdf37",
			"startsAt":    "2026-01-02T03:04:05Z",
		},
	}
}

func originTestWant() agentorigin.Origin {
	return agentorigin.Origin{
		Source:      "grafana",
		Kind:        "alert.firing",
		EventID:     "c6eadffa33fcdf37:2026-01-02T03:04:05Z",
		AlertName:   "High CPU",
		Severity:    "critical",
		Summary:     "CPU usage above 95%",
		Fingerprint: "c6eadffa33fcdf37",
		StartsAt:    "2026-01-02T03:04:05Z",
	}
}

func TestPrepareExtractsAgentOriginFields(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")
	a := New(herdr.NewClient("herdr-does-not-exist"), prompt.NewStore(promptsDir), nil)

	preparedValue, err := a.Prepare(action.Request{
		Event:  originTestEvent(),
		Params: mustMarshal(t, baseParams(cwd)),
	})
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	p, ok := preparedValue.(prepared)
	if !ok {
		t.Fatalf("Prepare() returned %T, want spawnagent.prepared", preparedValue)
	}
	if want := originTestWant(); p.origin != want {
		t.Errorf("prepared.origin = %+v, want %+v", p.origin, want)
	}
}

func TestExecuteRecordsAgentOrigin(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")

	bin, _ := newFakeHerdr(t, map[string]fakeResponse{
		"agent list":     {stdout: successAgentList},
		"workspace list": {stdout: successWorkspaceList},
		"tab create":     {stdout: successTabCreate},
		"agent start":    {stdout: successStart},
		"agent prompt":   {stdout: successPrompt},
	})
	store := &agentorigin.Store{Dir: filepath.Join(t.TempDir(), "origins")}
	a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), store)
	paramsRaw := mustMarshal(t, baseParams(cwd))
	if err := a.Validate(paramsRaw); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	preparedValue, err := a.Prepare(action.Request{Event: originTestEvent(), Params: paramsRaw})
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if err := a.Execute(context.Background(), preparedValue); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	got, found, err := store.Get("w1:p1")
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if !found {
		t.Fatal("store.Get() found = false, want true")
	}
	if got.RecordedAt.IsZero() {
		t.Error("recorded_at is zero, want non-zero")
	}
	got.RecordedAt = time.Time{}
	want := originTestWant()
	want.PaneID = "w1:p1"
	want.Agent = "alert-c6eadffa-f5edb4"
	if got != want {
		t.Errorf("stored origin = %+v, want %+v", got, want)
	}
}

func TestExecuteIgnoresAgentOriginWriteFailure(t *testing.T) {
	cwd := t.TempDir()
	promptsDir := t.TempDir()
	writeFile(t, filepath.Join(promptsDir, "investigate.md"), "Investigate {{ .labels.alertname }}")

	bin, logPath := newFakeHerdr(t, map[string]fakeResponse{
		"agent list":     {stdout: successAgentList},
		"workspace list": {stdout: successWorkspaceList},
		"tab create":     {stdout: successTabCreate},
		"agent start":    {stdout: successStart},
		"agent prompt":   {stdout: successPrompt},
	})
	blockedDir := filepath.Join(t.TempDir(), "blocked")
	writeFile(t, blockedDir, "not a directory")
	var logs bytes.Buffer
	a := New(herdr.NewClient(bin), prompt.NewStore(promptsDir), &agentorigin.Store{Dir: blockedDir})
	a.Logger = log.New(&logs, "", 0)

	if err := a.Execute(context.Background(), prepareForTest(t, a, baseParams(cwd))); err != nil {
		t.Fatalf("Execute() error = %v, want nil", err)
	}
	if !strings.Contains(logs.String(), "agent origin") {
		t.Errorf("log output = %q, want agent origin warning", logs.String())
	}
	if calls := readHerdrCalls(t, logPath); len(calls) != 5 {
		t.Errorf("herdr calls = %d, want 5", len(calls))
	}
}

func TestExecuteRejectsUnexpectedPreparedType(t *testing.T) {
	bin, logPath := newFakeHerdr(t, nil)
	a := New(herdr.NewClient(bin), prompt.NewStore(t.TempDir()), nil)

	err := a.Execute(context.Background(), "not prepared")
	if err == nil {
		t.Fatal("Execute() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "prepared") {
		t.Errorf("Execute() error = %q, want substring %q", err, "prepared")
	}
	if calls := readHerdrCalls(t, logPath); len(calls) != 0 {
		t.Errorf("Execute() invoked herdr: %#v", calls)
	}
}
