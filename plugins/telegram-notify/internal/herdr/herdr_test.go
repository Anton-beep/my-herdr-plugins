package herdr

import (
	"strings"
	"testing"
)

func TestParseEvent(t *testing.T) {
	raw := `{
		"event": "agent_status",
		"data": {
			"type": "agent",
			"pane_id": "pane-1",
			"workspace_id": "ws-1",
			"agent_status": "done",
			"agent": "pi-cli",
			"display_agent": "Pi",
			"title": "Fix the build"
		}
	}`

	event, err := ParseEvent(raw)
	if err != nil {
		t.Fatalf("ParseEvent() error = %v, want nil", err)
	}

	if event.Event != "agent_status" {
		t.Errorf("event.Event = %q, want %q", event.Event, "agent_status")
	}
	if event.Data.Type != "agent" {
		t.Errorf("event.Data.Type = %q, want %q", event.Data.Type, "agent")
	}
	if event.Data.PaneID != "pane-1" {
		t.Errorf("event.Data.PaneID = %q, want %q", event.Data.PaneID, "pane-1")
	}
	if event.Data.WorkspaceID != "ws-1" {
		t.Errorf("event.Data.WorkspaceID = %q, want %q", event.Data.WorkspaceID, "ws-1")
	}
	if event.Data.AgentStatus != "done" {
		t.Errorf("event.Data.AgentStatus = %q, want %q", event.Data.AgentStatus, "done")
	}
	if event.Data.Agent != "pi-cli" {
		t.Errorf("event.Data.Agent = %q, want %q", event.Data.Agent, "pi-cli")
	}
	if event.Data.DisplayAgent != "Pi" {
		t.Errorf("event.Data.DisplayAgent = %q, want %q", event.Data.DisplayAgent, "Pi")
	}
	if event.Data.Title != "Fix the build" {
		t.Errorf("event.Data.Title = %q, want %q", event.Data.Title, "Fix the build")
	}
}

func TestParseEventErrors(t *testing.T) {
	for name, raw := range map[string]string{
		"invalid json":  `{"event": "agent_status",`,
		"empty":         "",
		"not an object": `"just a string"`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseEvent(raw); err == nil {
				t.Fatal("ParseEvent() error = nil, want non-nil")
			}
		})
	}
}

func TestParseContext(t *testing.T) {
	raw := `{
		"workspace_label": "project",
		"tab_label": "agent",
		"workspace_id": "ws-1",
		"tab_id": "tab-1",
		"focused_pane_id": "pane-1",
		"focused_pane_agent": "pi",
		"focused_pane_status": "done",
		"unknown_future_field": "ignored"
	}`

	ctx, err := ParseContext(raw)
	if err != nil {
		t.Fatalf("ParseContext() error = %v, want nil", err)
	}

	if ctx.WorkspaceLabel != "project" {
		t.Errorf("ctx.WorkspaceLabel = %q, want %q", ctx.WorkspaceLabel, "project")
	}
	if ctx.TabLabel != "agent" {
		t.Errorf("ctx.TabLabel = %q, want %q", ctx.TabLabel, "agent")
	}
	if ctx.WorkspaceID != "ws-1" {
		t.Errorf("ctx.WorkspaceID = %q, want %q", ctx.WorkspaceID, "ws-1")
	}
	if ctx.TabID != "tab-1" {
		t.Errorf("ctx.TabID = %q, want %q", ctx.TabID, "tab-1")
	}
	if ctx.FocusedPaneID != "pane-1" {
		t.Errorf("ctx.FocusedPaneID = %q, want %q", ctx.FocusedPaneID, "pane-1")
	}
	if ctx.FocusedPaneAgent != "pi" {
		t.Errorf("ctx.FocusedPaneAgent = %q, want %q", ctx.FocusedPaneAgent, "pi")
	}
	if ctx.FocusedPaneStatus != "done" {
		t.Errorf("ctx.FocusedPaneStatus = %q, want %q", ctx.FocusedPaneStatus, "done")
	}
}

func TestParseContextErrors(t *testing.T) {
	for name, raw := range map[string]string{
		"invalid json": `{"workspace_label":`,
		"empty":        "",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseContext(raw); err == nil {
				t.Fatal("ParseContext() error = nil, want non-nil")
			}
		})
	}
}

func TestShouldNotify(t *testing.T) {
	tests := []struct {
		status string
		want   bool
	}{
		{status: "done", want: true},
		{status: " done ", want: true},
		{status: "DONE", want: true},
		{status: "", want: false},
		{status: "   ", want: false},
		{status: "idle", want: false},
		{status: "working", want: false},
		{status: "blocked", want: true},
		{status: " blocked ", want: true},
		{status: "BLOCKED", want: true},
		{status: "unknown", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			event := Event{Data: EventData{AgentStatus: tc.status}}
			if got := ShouldNotify(event); got != tc.want {
				t.Errorf("ShouldNotify(%q) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}

func TestIsDone(t *testing.T) {
	tests := []struct {
		status string
		want   bool
	}{
		{status: "done", want: true},
		{status: " done ", want: true},
		{status: "DONE", want: true},
		{status: "", want: false},
		{status: "idle", want: false},
		{status: "working", want: false},
		{status: "blocked", want: false},
		{status: "unknown", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			if got := IsDone(tc.status); got != tc.want {
				t.Errorf("IsDone(%q) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}

func TestIsBlocked(t *testing.T) {
	tests := []struct {
		status string
		want   bool
	}{
		{status: "blocked", want: true},
		{status: " BLOCKED ", want: true},
		{status: "", want: false},
		{status: "   ", want: false},
		{status: "done", want: false},
		{status: "idle", want: false},
		{status: "working", want: false},
		{status: "unknown", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			if got := IsBlocked(tc.status); got != tc.want {
				t.Errorf("IsBlocked(%q) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}

func TestSameStatus(t *testing.T) {
	tests := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{name: "same blocked", a: "blocked", b: "blocked", want: true},
		{name: "normalized blocked", a: " BLOCKED ", b: "blocked", want: true},
		{name: "done versus blocked", a: "done", b: "blocked", want: false},
		{name: "blocked versus empty", a: "blocked", b: "", want: false},
		{name: "both empty", a: "", b: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameStatus(tc.a, tc.b); got != tc.want {
				t.Errorf("SameStatus(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestFormatMessage(t *testing.T) {
	tests := []struct {
		name  string
		event Event
		ctx   Context
		want  string
	}{
		{
			name:  "full data",
			event: Event{Data: EventData{DisplayAgent: "Pi", Agent: "pi-cli"}},
			ctx:   Context{WorkspaceLabel: "project", TabLabel: "agent"},
			want:  "✅ Pi finished\nproject · agent",
		},
		{
			name:  "blank display agent uses trimmed data agent",
			event: Event{Data: EventData{DisplayAgent: "  ", Agent: "  pi-cli  "}},
			ctx:   Context{WorkspaceLabel: "project", TabLabel: "agent"},
			want:  "✅ pi-cli finished\nproject · agent",
		},
		{
			name:  "blank data agent uses focused pane agent",
			event: Event{Data: EventData{DisplayAgent: "", Agent: "   "}},
			ctx:   Context{FocusedPaneAgent: "  pi-pane  ", WorkspaceLabel: "project", TabLabel: "agent"},
			want:  "✅ pi-pane finished\nproject · agent",
		},
		{
			name:  "all agent fields blank uses Agent",
			event: Event{},
			ctx:   Context{WorkspaceLabel: "project", TabLabel: "agent"},
			want:  "✅ Agent finished\nproject · agent",
		},
		{
			name:  "blank workspace label uses workspace id",
			event: Event{Data: EventData{DisplayAgent: "Pi"}},
			ctx:   Context{WorkspaceLabel: "  ", WorkspaceID: "ws-1", TabLabel: "agent"},
			want:  "✅ Pi finished\nws-1 · agent",
		},
		{
			name:  "blank tab label uses tab id",
			event: Event{Data: EventData{DisplayAgent: "Pi"}},
			ctx:   Context{WorkspaceLabel: "project", TabLabel: "", TabID: "tab-1"},
			want:  "✅ Pi finished\nproject · tab-1",
		},
		{
			name:  "only workspace present",
			event: Event{Data: EventData{DisplayAgent: "Pi"}},
			ctx:   Context{WorkspaceLabel: "project"},
			want:  "✅ Pi finished\nproject",
		},
		{
			name:  "only tab present",
			event: Event{Data: EventData{DisplayAgent: "Pi"}},
			ctx:   Context{TabID: "tab-1"},
			want:  "✅ Pi finished\ntab-1",
		},
		{
			name:  "no location omits second line",
			event: Event{Data: EventData{DisplayAgent: "Pi"}},
			ctx:   Context{},
			want:  "✅ Pi finished",
		},
		{
			name:  "blocked event with display agent and location",
			event: Event{Data: EventData{AgentStatus: "blocked", DisplayAgent: "Pi"}},
			ctx:   Context{WorkspaceLabel: "project", TabLabel: "agent"},
			want:  "⚠️ Pi blocked\nproject · agent",
		},
		{
			name:  "blocked event with blank display agent uses agent fallback",
			event: Event{Data: EventData{AgentStatus: "blocked", DisplayAgent: "  ", Agent: "pi-cli"}},
			ctx:   Context{WorkspaceLabel: "project", TabLabel: "agent"},
			want:  "⚠️ pi-cli blocked\nproject · agent",
		},
		{
			name:  "blocked event with no location omits second line",
			event: Event{Data: EventData{AgentStatus: "blocked", DisplayAgent: "Pi"}},
			ctx:   Context{},
			want:  "⚠️ Pi blocked",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatMessage(tc.event, tc.ctx, AgentState{}, Details{}); got != tc.want {
				t.Errorf("FormatMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatMessageWithDetails(t *testing.T) {
	event := Event{Data: EventData{AgentStatus: "done", DisplayAgent: "Pi"}}
	ctx := Context{WorkspaceLabel: "project", TabLabel: "agent"}
	state := AgentState{Cwd: "/repo", Name: "alert-1"}
	details := Details{Task: "  fix\n the build  ", LastMessage: "Implemented\nall tests"}

	got := FormatMessage(event, ctx, state, details)
	want := "✅ Pi finished\nproject · agent\nProject: /repo\nName: alert-1\nTask: fix the build\nReply: Implemented\nall tests"
	if got != want {
		t.Errorf("FormatMessage() = %q, want %q", got, want)
	}
}

func TestFormatMessageOmitsNameMatchingAgentLabel(t *testing.T) {
	event := Event{Data: EventData{AgentStatus: "done", DisplayAgent: "Pi"}}
	state := AgentState{Name: "Pi"}

	got := FormatMessage(event, Context{}, state, Details{})
	want := "✅ Pi finished"
	if got != want {
		t.Errorf("FormatMessage() = %q, want %q", got, want)
	}
}

func TestFormatMessageBlockedWithDetails(t *testing.T) {
	event := Event{Data: EventData{AgentStatus: "blocked", DisplayAgent: "Pi"}}
	ctx := Context{WorkspaceLabel: "project", TabLabel: "agent"}
	details := Details{Task: "fix the build", LastMessage: "Approve edit?", Screen: "Allow editing a.go?\n[y] yes [n] no"}

	got := FormatMessage(event, ctx, AgentState{}, details)
	want := "⚠️ Pi blocked\nproject · agent\nTask: fix the build\nLast message: Approve edit?\nScreen: Allow editing a.go?\n[y] yes [n] no"
	if got != want {
		t.Errorf("FormatMessage() = %q, want %q", got, want)
	}
}

func TestFormatMessageTruncatesDetails(t *testing.T) {
	task := strings.Repeat("a", 400)
	reply := strings.Repeat("b", 1400)
	screen := strings.Repeat("c", 900)
	event := Event{Data: EventData{AgentStatus: "done", DisplayAgent: "Pi"}}
	got := FormatMessage(event, Context{}, AgentState{Cwd: strings.Repeat("d", 250)}, Details{Task: task, LastMessage: reply, Screen: screen})

	for _, tc := range []struct {
		line   string
		label  string
		length int
		head   bool
	}{
		{line: "Task:", label: "Task:", length: 300, head: true},
		{line: "Reply:", label: "Reply:", length: 1200, head: true},
		{line: "Screen:", label: "Screen:", length: 600, head: false},
	} {
		var value string
		for _, line := range strings.Split(got, "\n") {
			if strings.HasPrefix(line, tc.label+" ") {
				value = strings.TrimPrefix(line, tc.label+" ")
				break
			}
		}
		if value == "" {
			t.Fatalf("missing %s line in %q", tc.label, got)
		}
		if n := len([]rune(value)); n != tc.length {
			t.Errorf("%s value length = %d, want %d", tc.label, n, tc.length)
		}
		if tc.head && !strings.HasSuffix(value, "…") {
			t.Errorf("%s value = %q, want trailing ellipsis", tc.label, value)
		}
		if !tc.head && !strings.HasPrefix(value, "…") {
			t.Errorf("%s value = %q, want leading ellipsis", tc.label, value)
		}
	}

	huge := FormatMessage(Event{Data: EventData{AgentStatus: "done", DisplayAgent: strings.Repeat("z", 5000)}}, Context{}, AgentState{}, Details{})
	if n := len([]rune(huge)); n > 4000 {
		t.Errorf("message length = %d, want <= 4000", n)
	}
	if !strings.HasSuffix(huge, "…") {
		t.Errorf("message = %q, want trailing ellipsis", huge)
	}
}

func TestFormatMessageCleansScreen(t *testing.T) {
	raw := "╭────╮\r\n│ Approve? │  \r\n╰────╯\r\n\x00\r\nline one \r\nline two\r\n"
	got := FormatMessage(Event{Data: EventData{AgentStatus: "blocked", DisplayAgent: "Pi"}}, Context{}, AgentState{}, Details{Screen: raw})
	want := "⚠️ Pi blocked\nScreen: Approve?\nline one\nline two"
	if got != want {
		t.Errorf("FormatMessage() = %q, want %q", got, want)
	}
}

func TestFormatMessageLimitsScreenLines(t *testing.T) {
	lines := make([]string, 15)
	for i := range lines {
		lines[i] = "line-" + string(rune('a'+i))
	}
	got := FormatMessage(Event{Data: EventData{AgentStatus: "blocked", DisplayAgent: "Pi"}}, Context{}, AgentState{}, Details{Screen: strings.Join(lines, "\n")})
	want := "⚠️ Pi blocked\nScreen: " + strings.Join(lines[3:], "\n")
	if got != want {
		t.Errorf("FormatMessage() = %q, want %q", got, want)
	}
}

func TestFormatMessageProjectTailTruncated(t *testing.T) {
	path := strings.Repeat("x", 246) + "/repo"
	got := FormatMessage(Event{Data: EventData{AgentStatus: "done", DisplayAgent: "Pi"}}, Context{}, AgentState{Cwd: path}, Details{})
	const prefix = "Project: "
	if !strings.Contains(got, prefix) {
		t.Fatalf("FormatMessage() = %q, want Project line", got)
	}
	line := got[strings.Index(got, prefix)+len(prefix):]
	if n := len([]rune(line)); n != 200 {
		t.Errorf("Project value length = %d, want 200", n)
	}
	if !strings.HasPrefix(line, "…") {
		t.Errorf("Project value = %q, want leading ellipsis", line)
	}
	if !strings.HasSuffix(line, "/repo") {
		t.Errorf("Project value = %q, want suffix /repo", line)
	}
}
