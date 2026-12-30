package durable

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
)

type PromptTemplate struct {
	Name, Description, Workspace, Body string
}

func (r *Runtime) promptTemplates() []PromptTemplate {
	roots := r.WorkspaceRoots()
	if r.cfg.ConfigPath != "" {
		roots[""] = filepath.Dir(r.cfg.ConfigPath)
	}
	var result []PromptTemplate
	for workspace, base := range roots {
		dir := "prompts"
		if workspace != "" {
			dir = filepath.Join(".brus", dir)
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			continue
		}
		folder, err := root.Open(dir)
		if err != nil {
			root.Close()
			continue
		}
		var entries []os.DirEntry
		for {
			batch, readErr := folder.ReadDir(512)
			entries = append(entries, batch...)
			if readErr != nil {
				break
			}
		}
		folder.Close()
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), ".md")
			if !validAgentName.MatchString(name) {
				continue
			}
			f, e := root.Open(filepath.Join(dir, entry.Name()))
			if e != nil {
				continue
			}
			data, e := io.ReadAll(io.LimitReader(f, agent.MaxPromptFile+1))
			f.Close()
			if e != nil || len(data) > agent.MaxPromptFile || !utf8.Valid(data) {
				continue
			}
			meta, body := agent.ParseFrontmatter(string(data))
			if strings.TrimSpace(body) == "" {
				continue
			}
			result = append(result, PromptTemplate{Name: name, Workspace: workspace, Description: meta["description"], Body: strings.TrimSpace(body)})
		}
		root.Close()
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Workspace != result[j].Workspace {
			return result[i].Workspace > result[j].Workspace
		}
		return result[i].Name < result[j].Name
	})
	return result
}
