package launch

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rock-candy-labs/rock-candy/internal/store"
	"gopkg.in/yaml.v3"
)

// Skills are where Claude Code and Codex look for routines: .claude/skills and
// .agents/skills in the folder they open in. Rock Candy writes its tools that
// have a prompt there, as skills, each time an agent opens, so the agent offers
// them by name. Only the folders it wrote, marked by generatedMark, are
// replaced; anything else there stays.
var skillFolders = []string{filepath.Join(".claude", "skills"), filepath.Join(".agents", "skills")}

const generatedMark = ".rock-candy"

func writeSkills(s *store.Store, workspace, dir string) error {
	tools, err := s.AvailableTools(workspace)
	if err != nil {
		return err
	}
	for _, folder := range skillFolders {
		base := filepath.Join(dir, folder)
		old, _ := os.ReadDir(base)
		for _, e := range old {
			if _, err := os.Stat(filepath.Join(base, e.Name(), generatedMark)); err == nil {
				if err := os.RemoveAll(filepath.Join(base, e.Name())); err != nil {
					return err
				}
			}
		}
		for _, t := range tools {
			if t.Prompt == "" {
				continue
			}
			text, err := skillText(t)
			if err != nil {
				return err
			}
			skill := filepath.Join(base, t.ID)
			if _, err := os.Stat(skill); err == nil {
				continue // one the person made with the same name wins
			}
			if err := os.MkdirAll(skill, 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte(text), 0o600); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(skill, generatedMark), []byte(t.Dir+"\n"), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

// skillText turns a tool into a skill: the routine, with what the tool knows
// about its parameters, script and care with data.
func skillText(t store.Tool) (string, error) {
	prompt, err := os.ReadFile(t.PromptPath())
	if err != nil {
		return "", err
	}
	head, err := yaml.Marshal(map[string]string{"name": t.ID, "description": cmp.Or(t.When, t.Name)})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "---\n%s---\n\n<!-- Written by Rock Candy from %s. Edit it there. -->\n\n# %s\n\n", head, t.Dir, t.Name)
	if len(t.Params) > 0 {
		fmt.Fprintf(&b, "Parameters: %s. Ask me for any that is missing.\n", strings.Join(t.Params, ", "))
	}
	if t.Script != "" {
		fmt.Fprintf(&b, "Support script: %s", strings.Join(interpreter(t.ScriptPath()), " "))
		for _, p := range t.Params {
			b.WriteString(" <" + p + ">")
		}
		b.WriteString("\n")
	}
	if t.ChangesData {
		b.WriteString("This routine changes data: before changing anything, show what will be affected and wait for my confirmation.\n")
	}
	b.WriteString("\n")
	b.Write(prompt)
	return b.String(), nil
}

// Skill is a routine an agent has installed, outside Rock Candy.
type Skill struct {
	Name, Description string
	Hint              string // what to pass, when the skill takes arguments
	Agent             Agent
}

// AgentSkills lists the personal skills of the installed agents: Claude Code's
// in ~/.claude/skills and Codex's in ~/.agents/skills.
func AgentSkills() []Skill {
	home, _ := os.UserHomeDir()
	claude := filepath.Join(home, ".claude")
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		claude = dir
	}
	places := map[string]string{"claude": filepath.Join(claude, "skills"), "codex": filepath.Join(home, ".agents", "skills")}
	var skills []Skill
	for _, a := range Agents {
		if _, err := exec.LookPath(a.ID); err != nil || places[a.ID] == "" {
			continue
		}
		entries, _ := os.ReadDir(places[a.ID])
		for _, e := range entries {
			if e.Name() == "synced" || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(places[a.ID], e.Name())
			if _, err := os.Stat(filepath.Join(dir, generatedMark)); err == nil {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
			if err != nil {
				continue
			}
			var head struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
				Hint        string `yaml:"argument-hint"`
				Invocable   *bool  `yaml:"user-invocable"`
			}
			frontmatter(data, &head)
			if head.Invocable != nil && !*head.Invocable {
				continue
			}
			skills = append(skills, Skill{Name: cmp.Or(head.Name, e.Name()), Description: head.Description, Hint: head.Hint, Agent: a})
		}
	}
	slices.SortStableFunc(skills, func(a, b Skill) int { return cmp.Compare(a.Name, b.Name) })
	return skills
}

// frontmatter reads the YAML between the --- lines at the top of a file.
func frontmatter(data []byte, into any) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !bytes.HasPrefix(data, []byte("---")) {
		return
	}
	rest := data[3:]
	end := bytes.Index(rest, []byte("\n---"))
	if end < 0 {
		return
	}
	yaml.Unmarshal(rest[:end], into)
}

// RunSkill opens an agent with the context of a workspace, or the global one,
// already running a skill: /name for Claude Code, $name for Codex. Claude Code
// takes the session id given, if any, so the session can be continued later.
func RunSkill(s *store.Store, workspace string, k Skill, args, session string) (*exec.Cmd, error) {
	call := "/" + k.Name
	if k.Agent.ID == "codex" {
		call = "$" + k.Name
	}
	if args = strings.TrimSpace(args); args != "" {
		call += " " + args
	}
	cmd, err := withContext(s, k.Agent, workspace, call)
	if err == nil && session != "" && k.Agent.ID == "claude" {
		cmd.Args = slices.Concat(cmd.Args[:1], []string{"--session-id", session}, cmd.Args[1:])
	}
	return cmd, err
}
