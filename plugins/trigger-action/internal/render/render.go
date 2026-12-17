package render

import (
	"bytes"
	"fmt"
	"text/template"
	"text/template/parse"
)

// Template is a parsed text template that renders event fields.
type Template struct {
	name string
	tmpl *template.Template
}

// Compile parses text as a template named name.
func Compile(name, text string) (*Template, error) {
	tmpl, err := template.New(name).Option("missingkey=zero").Parse(text)
	if err != nil {
		return nil, fmt.Errorf("compile template %q: %w", name, err)
	}
	return &Template{name: name, tmpl: tmpl}, nil
}

// Render validates that every top-level field referenced by the template
// exists in fields, then executes the template against fields.
func (t *Template) Render(fields map[string]any) (string, error) {
	for _, tmpl := range t.tmpl.Templates() {
		if tmpl.Tree == nil || tmpl.Tree.Root == nil {
			continue
		}
		if err := validateNode(tmpl.Tree.Root, fields); err != nil {
			return "", fmt.Errorf("render template %q: %w", t.name, err)
		}
	}

	var buf bytes.Buffer
	if err := t.tmpl.Execute(&buf, fields); err != nil {
		return "", fmt.Errorf("render template %q: %w", t.name, err)
	}
	return buf.String(), nil
}

// String compiles and renders text in one step.
func String(name, text string, fields map[string]any) (string, error) {
	tmpl, err := Compile(name, text)
	if err != nil {
		return "", err
	}
	return tmpl.Render(fields)
}

func validateNode(node parse.Node, fields map[string]any) error {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		for _, child := range n.Nodes {
			if err := validateNode(child, fields); err != nil {
				return err
			}
		}
	case *parse.ActionNode:
		if n == nil {
			return nil
		}
		return validateNode(n.Pipe, fields)
	case *parse.FieldNode:
		if n == nil || len(n.Ident) == 0 {
			return nil
		}
		root := n.Ident[0]
		if _, ok := fields[root]; !ok {
			return fmt.Errorf("unknown top-level field %q", root)
		}
	case *parse.PipeNode:
		if n == nil {
			return nil
		}
		for _, decl := range n.Decl {
			if err := validateNode(decl, fields); err != nil {
				return err
			}
		}
		for _, cmd := range n.Cmds {
			if err := validateNode(cmd, fields); err != nil {
				return err
			}
		}
	case *parse.CommandNode:
		if n == nil {
			return nil
		}
		for _, arg := range n.Args {
			if err := validateNode(arg, fields); err != nil {
				return err
			}
		}
	case *parse.ChainNode:
		if n == nil {
			return nil
		}
		return validateNode(n.Node, fields)
	case *parse.IfNode:
		return validateBranch(&n.BranchNode, fields)
	case *parse.RangeNode:
		return validateBranch(&n.BranchNode, fields)
	case *parse.WithNode:
		return validateBranch(&n.BranchNode, fields)
	case *parse.TemplateNode:
		if n == nil {
			return nil
		}
		return validateNode(n.Pipe, fields)
	}
	return nil
}

func validateBranch(branch *parse.BranchNode, fields map[string]any) error {
	if branch == nil {
		return nil
	}
	if err := validateNode(branch.Pipe, fields); err != nil {
		return err
	}
	if err := validateNode(branch.List, fields); err != nil {
		return err
	}
	return validateNode(branch.ElseList, fields)
}
