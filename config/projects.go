package config

import (
	"os"
	"path/filepath"
	"slices"
	"time"
)

func isGitDir(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".git"))
	return err == nil
}

// OpenProject adds path as a tab (if it isn't one already), selects it and
// saves the config.
func (c *Config) OpenProject(path string) error {
	open := false
	for _, p := range c.OpenProjects {
		if p == path {
			open = true
			break
		}
	}
	if !open {
		c.OpenProjects = append(c.OpenProjects, path)
	}
	c.HiddenProjects = without(c.HiddenProjects, path) // added again: show it
	c.ActiveProject = path
	if c.ProjectAdded == nil {
		c.ProjectAdded = map[string]time.Time{}
	}
	c.ProjectAdded[path] = time.Now()
	return SaveConfig(c)
}

// CloseProject removes path from the tabs and saves the config. If it was the
// active tab, the first remaining tab becomes active.
func (c *Config) CloseProject(path string) error {
	open := without(c.OpenProjects, path)
	c.OpenProjects = open
	c.HiddenProjects = without(c.HiddenProjects, path)
	delete(c.ProjectAdded, path)
	if c.ActiveProject == path {
		c.ActiveProject = ""
		if len(open) > 0 {
			c.ActiveProject = open[0]
		}
		for _, p := range open {
			if !slices.Contains(c.HiddenProjects, p) {
				c.ActiveProject = p
				break
			}
		}
	}
	return SaveConfig(c)
}

// SetProjectOrder saves a new tab order. Paths in order that aren't open
// projects (temporary tabs) are left out; open projects missing from it keep
// their place at the end.
func (c *Config) SetProjectOrder(order []string) error {
	var open []string
	for _, p := range order {
		if slices.Contains(c.OpenProjects, p) && !slices.Contains(open, p) {
			open = append(open, p)
		}
	}
	for _, p := range c.OpenProjects {
		if !slices.Contains(open, p) {
			open = append(open, p)
		}
	}
	c.OpenProjects = open
	return SaveConfig(c)
}

// SetProjectHidden takes path off the tab row, or puts it back, and saves. A
// project put back counts as just added, so a quiet one shows for a while too.
func (c *Config) SetProjectHidden(path string, hidden bool) error {
	c.HiddenProjects = without(c.HiddenProjects, path)
	if hidden {
		c.HiddenProjects = append(c.HiddenProjects, path)
	} else {
		if c.ProjectAdded == nil {
			c.ProjectAdded = map[string]time.Time{}
		}
		c.ProjectAdded[path] = time.Now()
	}
	return SaveConfig(c)
}

// without returns a copy of list with s left out.
func without(list []string, s string) []string {
	var out []string
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}

// StartProject returns the project to open when cs starts outside a git
// repository: the last active tab, else the first open tab that still exists.
// It returns "" when there is none, so the caller should show the picker.
func (c *Config) StartProject() string {
	if c.ActiveProject != "" && isGitDir(c.ActiveProject) {
		return c.ActiveProject
	}
	for _, p := range c.OpenProjects {
		if isGitDir(p) {
			return p
		}
	}
	return ""
}
