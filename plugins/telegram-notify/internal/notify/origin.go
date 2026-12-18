package notify

import (
	"strings"

	"github.com/Anton-beep/my-herdr-plugins/shared/agentorigin"
)

func enrichMessage(base string, origin agentorigin.Origin, output string) string {
	message := base + "\n\n" + triggerBlock(origin)
	if trimmed := strings.TrimSpace(output); trimmed != "" {
		message += "\n\nAgent output:\n" + trimmed
	}
	return message
}

func triggerBlock(origin agentorigin.Origin) string {
	lines := []string{"Trigger: " + triggerTitle(origin)}

	var details []string
	if severity := singleLine(origin.Severity); severity != "" {
		details = append(details, "severity: "+severity)
	}
	if summary := singleLine(origin.Summary); summary != "" {
		details = append(details, "summary: "+summary)
	}
	if len(details) > 0 {
		lines = append(lines, strings.Join(details, " · "))
	}

	var identity []string
	if fingerprint := singleLine(origin.Fingerprint); fingerprint != "" {
		identity = append(identity, "fingerprint: "+fingerprint)
	}
	if startsAt := singleLine(origin.StartsAt); startsAt != "" {
		identity = append(identity, "startsAt: "+startsAt)
	}
	if len(identity) == 0 {
		if eventID := singleLine(origin.EventID); eventID != "" {
			identity = append(identity, "event: "+eventID)
		}
	}
	if len(identity) > 0 {
		lines = append(lines, strings.Join(identity, " · "))
	}

	return strings.Join(lines, "\n")
}

func triggerTitle(origin agentorigin.Origin) string {
	source := singleLine(origin.Source)
	kind := singleLine(origin.Kind)

	var title string
	switch {
	case source == "grafana" && kind == "alert.firing":
		title = "Grafana alert"
	case source != "" && kind != "":
		title = source + " " + kind
	case source != "":
		title = source
	case kind != "":
		title = kind
	}

	if alertName := singleLine(origin.AlertName); alertName != "" {
		if title != "" {
			title += " "
		}
		title += `"` + alertName + `"`
	}
	if title == "" {
		return "unknown"
	}
	return title
}

func singleLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}
