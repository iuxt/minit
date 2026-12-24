package menv

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"
	"text/template/parse"

	"github.com/yankeguo/minit/internal/mtmpl"
)

const EnvPrefixEnv = "MINIT_ENV_"

// Construct renders each template once, after the templates it references.
// Sort independent keys so dynamic lookups also see a reproducible environment.
func Construct(sys, extra map[string]string) (map[string]string, error) {
	env := make(map[string]string, len(sys)+len(extra))
	maps.Copy(env, sys)
	Merge(env, extra)
	pending := map[string]*template.Template{}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		name, ok := strings.CutPrefix(k, EnvPrefixEnv)
		if !ok {
			continue
		}
		if name == "" {
			return nil, fmt.Errorf("%s: missing variable name", k)
		}
		tpl, err := template.New(k).Funcs(mtmpl.Funcs).Option("missingkey=zero").Parse(env[k])
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", k, err)
		}
		pending[name] = tpl
		delete(env, k)
	}
	active := map[string]bool{}
	var render func(string) error
	render = func(name string) error {
		tpl := pending[name]
		if tpl == nil {
			return nil
		}
		if active[name] {
			return fmt.Errorf("cyclic dependency at %s%s", EnvPrefixEnv, name)
		}
		active[name] = true
		deps := map[string]bool{}
		collectEnvRefs(tpl, deps)
		for _, dep := range slices.Sorted(maps.Keys(deps)) {
			// Self references read the original value (or the empty
			// string), allowing both PATH extensions and defaults.
			if name == dep {
				continue
			}
			if err := render(dep); err != nil {
				return fmt.Errorf("%s: %w", tpl.Name(), err)
			}
		}
		var buf bytes.Buffer
		if err := tpl.Execute(&buf, map[string]any{"Env": env}); err != nil {
			return fmt.Errorf("render %s: %w", tpl.Name(), err)
		}
		env[name] = buf.String()
		delete(pending, name)
		delete(active, name)
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(pending)) {
		if err := render(name); err != nil {
			return nil, err
		}
	}
	return env, nil
}

// The root ($) survives with/range, but dot is rebound in their bodies.
// A named template gets a fresh root from its invocation argument.
func collectEnvRefs(tpl *template.Template, refs map[string]bool) {
	seen := map[string]bool{tpl.Name(): true}
	var visit func(parse.Node, bool)
	visit = func(node parse.Node, rootDot bool) {
		isRoot := func(s string) bool { return s == "$" || (rootDot && s == ".") }
		isEnv := func(s string) bool { return s == "$.Env" || (rootDot && s == ".Env") }
		switch n := node.(type) {
		case *parse.ListNode:
			if n != nil {
				for _, child := range n.Nodes {
					visit(child, rootDot)
				}
			}
		case *parse.IfNode:
			visit(n.Pipe, rootDot)
			visit(n.List, rootDot)
			visit(n.ElseList, rootDot)
		case *parse.RangeNode:
			visit(n.Pipe, rootDot)
			visit(n.List, false)
			visit(n.ElseList, rootDot)
		case *parse.WithNode:
			visit(n.Pipe, rootDot)
			visit(n.List, n.Pipe != nil && isRoot(n.Pipe.String()))
			visit(n.ElseList, rootDot)
		case *parse.ActionNode:
			visit(n.Pipe, rootDot)
		case *parse.TemplateNode:
			visit(n.Pipe, rootDot)
			if n.Pipe != nil && isRoot(n.Pipe.String()) && !seen[n.Name] {
				seen[n.Name] = true
				if sub := tpl.Lookup(n.Name); sub != nil {
					visit(sub.Root, true)
				}
			}
		case *parse.PipeNode:
			if n != nil {
				for _, cmd := range n.Cmds {
					visit(cmd, rootDot)
				}
			}
		case *parse.CommandNode:
			if len(n.Args) >= 3 && n.Args[0].String() == "index" && isEnv(n.Args[1].String()) {
				if key, ok := n.Args[2].(*parse.StringNode); ok {
					refs[key.Text] = true
				}
			}
			for _, arg := range n.Args {
				visit(arg, rootDot)
			}
		case *parse.ChainNode:
			if len(n.Field) > 0 && isEnv(n.Node.String()) {
				refs[n.Field[0]] = true
			}
			visit(n.Node, rootDot)
		case *parse.FieldNode:
			if rootDot && len(n.Ident) >= 2 && n.Ident[0] == "Env" {
				refs[n.Ident[1]] = true
			}
		case *parse.VariableNode:
			if len(n.Ident) >= 3 && n.Ident[0] == "$" && n.Ident[1] == "Env" {
				refs[n.Ident[2]] = true
			}
		}
	}
	visit(tpl.Root, true)
}
