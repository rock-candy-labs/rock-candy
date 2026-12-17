package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Tool is a reusable routine. With a prompt, an agent follows it and may use
// the script. With only a script, the script runs directly.
type Tool struct {
	ID          string   `yaml:"-"`
	Workspace   string   `yaml:"-"` // empty when global
	Dir         string   `yaml:"-"`
	Name        string   `yaml:"name"`
	When        string   `yaml:"when,omitempty"`
	Params      []string `yaml:"params,omitempty"`
	ChangesData bool     `yaml:"changes_data"`
	Script      string   `yaml:"script,omitempty"`
	Prompt      string   `yaml:"prompt,omitempty"`
}

func (t Tool) ScriptPath() string { return filepath.Join(t.Dir, t.Script) }
func (t Tool) PromptPath() string { return filepath.Join(t.Dir, t.Prompt) }

func (t Tool) Kind() string {
	switch {
	case t.Prompt != "" && t.Script != "":
		return "prompt + script"
	case t.Prompt != "":
		return "prompt"
	}
	return "script"
}

// NewTool describes a tool to add. Files are copied into the tool's folder; an
// empty source creates a starter file instead.
type NewTool struct {
	Workspace   string // empty for global
	Name        string
	When        string
	Params      []string
	ChangesData bool
	Script      *string
	Prompt      *string
}

const scriptTemplate = `#!/usr/bin/env bash
set -euo pipefail

# Parameters arrive in the order they were registered: $1, $2...
`

const promptTemplate = `# Goal

# Steps

# Cautions
`

// ScopeDir is the folder of a workspace, or the global one when empty.
func (s *Store) ScopeDir(workspace string) string {
	if workspace == "" {
		return filepath.Join(s.Root, "global")
	}
	return filepath.Join(s.Root, "workspaces", Slug(workspace))
}

func (s *Store) AddTool(n NewTool) (Tool, error) {
	t := Tool{ID: Slug(n.Name), Name: strings.TrimSpace(n.Name), When: strings.TrimSpace(n.When), ChangesData: n.ChangesData}
	if t.ID == "" {
		return t, errors.New("enter a name with letters or numbers")
	}
	if n.Script == nil && n.Prompt == nil {
		return t, errors.New("a tool needs a script, a prompt or both")
	}
	if n.Workspace != "" {
		w, err := s.Workspace(n.Workspace)
		if err != nil {
			return t, err
		}
		t.Workspace = w.ID
	}
	for _, p := range n.Params {
		if p = strings.TrimSpace(p); p != "" {
			t.Params = append(t.Params, p)
		}
	}
	t.Dir = filepath.Join(s.ScopeDir(t.Workspace), "tools", t.ID)
	if exists(t.Dir) {
		return t, fmt.Errorf("tool %q already exists", t.ID)
	}

	// Read every source before writing, so a wrong path leaves nothing behind.
	files := map[string][]byte{}
	if n.Script != nil {
		data, ext, err := source(*n.Script, scriptTemplate, ".sh")
		if err != nil {
			return t, err
		}
		t.Script = "run" + ext
		files[t.Script] = data
	}
	if n.Prompt != nil {
		data, _, err := source(*n.Prompt, promptTemplate, ".md")
		if err != nil {
			return t, err
		}
		t.Prompt = "prompt.md"
		files[t.Prompt] = data
	}
	if err := os.MkdirAll(t.Dir, 0o700); err != nil {
		return t, err
	}
	for name, data := range files {
		mode := os.FileMode(0o600)
		if name == t.Script {
			mode = 0o700
		}
		if err := os.WriteFile(filepath.Join(t.Dir, name), data, mode); err != nil {
			return t, err
		}
	}
	return t, write(filepath.Join(t.Dir, "tool.yaml"), t)
}

func source(path, template, ext string) ([]byte, string, error) {
	if path = strings.TrimSpace(path); path == "" {
		return []byte(template), ext, nil
	}
	path, err := absolute(path)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(path)
	return data, filepath.Ext(path), err
}

// Tools lists the tools of one scope only.
func (s *Store) Tools(workspace string) ([]Tool, error) {
	workspace = Slug(workspace)
	return list(filepath.Join(s.ScopeDir(workspace), "tools"), "tool.yaml", func(id string) (Tool, error) {
		t := Tool{ID: id, Workspace: workspace, Dir: filepath.Join(s.ScopeDir(workspace), "tools", id)}
		err := read(filepath.Join(t.Dir, "tool.yaml"), &t)
		if err == nil && t.Script == "" && t.Prompt == "" {
			err = fmt.Errorf("%s/tool.yaml: set a script or a prompt", t.Dir)
		}
		return t, err
	})
}

// AvailableTools lists a workspace's tools, then the global ones.
func (s *Store) AvailableTools(workspace string) ([]Tool, error) {
	global, err := s.Tools("")
	if err != nil || workspace == "" {
		return global, err
	}
	own, err := s.Tools(workspace)
	return append(own, global...), err
}

// Tool finds a tool, preferring the workspace's over a global one.
func (s *Store) Tool(workspace, ref string) (Tool, error) {
	if workspace != "" {
		if _, err := s.Workspace(workspace); err != nil {
			return Tool{}, err
		}
	}
	tools, err := s.AvailableTools(workspace)
	if err != nil {
		return Tool{}, err
	}
	i := slices.IndexFunc(tools, func(t Tool) bool { return t.ID == Slug(ref) })
	if i < 0 {
		return Tool{}, fmt.Errorf("tool %q not found", ref)
	}
	return tools[i], nil
}

// RemoveTool deletes the tool's folder.
func (s *Store) RemoveTool(workspace, id string) error {
	id = Slug(id)
	if id == "" {
		return errors.New("enter the tool")
	}
	return os.RemoveAll(filepath.Join(s.ScopeDir(workspace), "tools", id))
}
