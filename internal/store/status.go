package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// States of a project that the task changes in its own folder.
const (
	NotVersioned    = "not versioned"
	InProjectFolder = "in the project's folder"
)

// ProjectStatus is what git says about one project of a task.
type ProjectStatus struct {
	ID    string
	State string
}

// TaskStatus summarizes a task from its files and its worktrees, so it never
// gets out of date. It does not ask GitHub about pull requests.
type TaskStatus struct {
	State    string
	Activity time.Time // last change seen in the task
	Projects []ProjectStatus
}

// Status reads the state of a task. The most urgent state of its projects wins.
func (s *Store) Status(t Task) TaskStatus {
	st := TaskStatus{State: "new"}
	dir := s.TaskDir(t)
	st.Activity = newest(s.taskFile(t.Workspace, t.ID), filepath.Join(dir, "AGENTS.md"), filepath.Join(dir, "plan.md"))
	rank := map[string]int{}
	for _, id := range t.Projects {
		ps, when := s.projectStatus(t, id)
		if when.After(st.Activity) {
			st.Activity = when
		}
		st.Projects = append(st.Projects, ps)
		switch {
		case ps.State == "uncommitted changes":
			rank["in progress"]++
		case strings.HasSuffix(ps.State, "not pushed"):
			rank["commits not pushed"]++
		case ps.State == "pushed":
			rank["pushed"]++
		case ps.State == "committed":
			rank["committed"]++
		}
	}
	for _, state := range []string{"in progress", "commits not pushed", "committed", "pushed"} {
		if rank[state] > 0 {
			st.State = state
			return st
		}
	}
	switch {
	case exists(filepath.Join(dir, "plan.md")):
		st.State = "planned"
	case exists(filepath.Join(dir, "AGENTS.md")):
		st.State = "started"
	}
	return st
}

func (s *Store) projectStatus(t Task, id string) (ProjectStatus, time.Time) {
	ps := ProjectStatus{ID: id, State: "no worktree"}
	dir := s.Worktree(t, id)
	if s.InPlace(t, id) {
		// Other tasks and the person use the same folder, so its changes say
		// nothing about this one.
		ps.State = InProjectFolder
		if p, err := s.Project(id); err == nil && p.Unversioned() {
			ps.State = NotVersioned
		}
		return ps, time.Time{}
	}
	if !exists(dir) {
		return ps, time.Time{}
	}
	var when time.Time
	if files, err := git(dir, "status", "--porcelain"); err == nil && files != "" {
		ps.State = "uncommitted changes"
		var changed []string
		for _, line := range strings.Split(files, "\n") {
			if len(line) > 3 {
				changed = append(changed, filepath.Join(dir, strings.Trim(line[3:], `"`)))
			}
		}
		when = newest(changed...)
	}
	from, err := s.taskBase(t, id)
	if err != nil {
		return ps, when
	}
	ahead, _ := git(dir, "rev-list", "--count", from+"..HEAD")
	if ahead == "0" || ahead == "" {
		if ps.State == "no worktree" {
			ps.State = "no changes"
		}
		return ps, when
	}
	if stamp, err := git(dir, "log", "-1", "--format=%ct"); err == nil {
		if sec, err := strconv.ParseInt(stamp, 10, 64); err == nil && time.Unix(sec, 0).After(when) {
			when = time.Unix(sec, 0)
		}
	}
	if ps.State == "uncommitted changes" {
		return ps, when
	}
	p, err := s.Project(id)
	if err != nil || p.Remote == "" {
		ps.State = "committed"
		return ps, when
	}
	unpushed, _ := git(dir, "rev-list", "--count", "HEAD", "--not", "--remotes=origin")
	if unpushed != "0" && unpushed != "" {
		ps.State = unpushed + " commit(s) not pushed"
	} else {
		ps.State = "pushed"
	}
	return ps, when
}

// newest is the latest modification time among the files that exist.
func newest(paths ...string) time.Time {
	var latest time.Time
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return latest
}

// WorkTask pairs a task with its status.
type WorkTask struct {
	Task
	Status TaskStatus
}

// RecentTasks lists the open tasks of every workspace, or of one, with the
// most recently active first.
func (s *Store) RecentTasks(workspace string) ([]WorkTask, error) {
	ids := []string{workspace}
	if workspace == "" {
		workspaces, err := s.Workspaces()
		if err != nil {
			return nil, err
		}
		ids = nil
		for _, w := range workspaces {
			ids = append(ids, w.ID)
		}
	}
	var all []WorkTask
	for _, id := range ids {
		tasks, err := s.Tasks(id)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			all = append(all, WorkTask{t, s.Status(t)})
		}
	}
	slices.SortStableFunc(all, func(a, b WorkTask) int { return b.Status.Activity.Compare(a.Status.Activity) })
	return all, nil
}

// Ago says how long ago something happened, in the largest whole unit.
func Ago(when time.Time) string {
	if when.IsZero() {
		return "no activity"
	}
	d := time.Since(when)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
