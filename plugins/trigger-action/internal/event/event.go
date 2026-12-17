package event

// Event is a normalized trigger event ready for route matching and templating.
type Event struct {
	Source string
	Kind   string
	ID     string
	Fields map[string]any
}
