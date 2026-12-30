package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/agent"
	"github.com/bmatcuk/doublestar/v4"
	"github.com/charlievieth/fastwalk"
	ignore "github.com/sabhiram/go-gitignore"
)

const (
	defaultGlobLimit = 100
	maxGlobMatches   = 500
	maxGrepLineChars = 300
)

type gitIgnoreStack struct {
	mu       sync.RWMutex
	matchers map[string]*ignore.GitIgnore
}

func newGitIgnoreStack(root string) *gitIgnoreStack {
	s := &gitIgnoreStack{matchers: map[string]*ignore.GitIgnore{}}
	s.loadDir(root, ".")
	return s
}

func (s *gitIgnoreStack) loadDir(root, relDir string) {
	p := filepath.Join(root, ".gitignore")
	if relDir != "." && relDir != "" {
		p = filepath.Join(root, filepath.FromSlash(relDir), ".gitignore")
	}
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	gi, err := ignore.CompileIgnoreFile(p)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.matchers[relDir] = gi
	s.mu.Unlock()
}

func (s *gitIgnoreStack) isIgnored(relSlash string, isDir bool) bool {
	if relSlash == "" || relSlash == "." {
		return false
	}
	checkPath := relSlash
	if isDir {
		checkPath += "/"
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if rootGI := s.matchers["."]; rootGI != nil {
		if rootGI.MatchesPath(checkPath) {
			return true
		}
	}
	// Check ancestor directories that had a nested .gitignore.
	dir := filepath.ToSlash(filepath.Dir(relSlash))
	for dir != "." && dir != "" {
		if gi := s.matchers[dir]; gi != nil {
			sub := strings.TrimPrefix(checkPath, dir+"/")
			if gi.MatchesPath(sub) {
				return true
			}
		}
		parent := filepath.ToSlash(filepath.Dir(dir))
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

func globTool() agent.Tool {
	return agent.Tool{
		Name:        "glob",
		Description: "Match file paths under the workspace using doublestar glob syntax (supports ** and {a,b}, respects .gitignore)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string", "description": "Glob pattern such as **/*.go or src/**/*.{ts,tsx}"},
				"exclude": map[string]string{"type": "string", "description": "Optional glob to exclude"},
				"offset":  map[string]string{"type": "integer", "description": "Matches to skip"},
				"limit":   map[string]string{"type": "integer", "description": "Max paths to return (default 100, max 500)"},
				"dir":     map[string]any{"type": "string", "description": "Optional relative subdirectory to search under (default .)"},
			},
			"required":             []string{"path"},
			"additionalProperties": false,
		},
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string, _ func(string)) (agent.ToolResult, error) {
			var a struct {
				Path          string `json:"path"`
				Dir           string `json:"dir"`
				Exclude       string
				Offset, Limit int
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return agent.ToolResult{}, err
			}
			if a.Path == "" {
				return agent.ToolResult{}, errors.New("missing path")
			}
			pattern := filepath.ToSlash(a.Path)
			if !doublestar.ValidatePattern(pattern) || !doublestar.ValidatePattern(a.Exclude) {
				return agent.ToolResult{}, errors.New("invalid glob pattern")
			}
			relDir := a.Dir
			if relDir == "" {
				relDir = "."
			}
			if !filepath.IsLocal(relDir) {
				return agent.ToolResult{}, errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return agent.ToolResult{}, err
			}
			defer r.Close()
			if st, err := r.Stat(relDir); err != nil || !st.IsDir() {
				if err != nil {
					return agent.ToolResult{}, err
				}
				return agent.ToolResult{}, errors.New("search path is not a directory")
			}
			realRoot, err := filepath.EvalSymlinks(root)
			if err != nil {
				return agent.ToolResult{}, err
			}
			searchAbs := realRoot
			if relDir != "." {
				searchAbs = filepath.Join(realRoot, relDir)
			}
			gi := newGitIgnoreStack(realRoot)
			if relDir != "." {
				// Load any .gitignore between root and searchAbs.
				d := filepath.ToSlash(relDir)
				for d != "." && d != "" {
					gi.loadDir(realRoot, d)
					parent := filepath.ToSlash(filepath.Dir(d))
					if parent == d {
						break
					}
					d = parent
				}
			}

			var mu sync.Mutex
			var paths []string
			conf := fastwalk.Config{Follow: false}
			err = fastwalk.Walk(&conf, searchAbs, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return nil
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if d.Type()&fs.ModeSymlink != 0 {
					return nil
				}
				relFull, rerr := filepath.Rel(realRoot, path)
				if rerr != nil {
					return nil
				}
				relFullSlash := filepath.ToSlash(relFull)
				if d.IsDir() {
					if d.Name() == ".git" {
						return fs.SkipDir
					}
					if relFullSlash != "." && gi.isIgnored(relFullSlash, true) {
						return fs.SkipDir
					}
					if relFullSlash != "." {
						gi.loadDir(realRoot, relFullSlash)
					}
					return nil
				}
				if gi.isIgnored(relFullSlash, false) {
					return nil
				}
				matchTarget := relFullSlash
				if relDir != "." {
					if sub, serr := filepath.Rel(searchAbs, path); serr == nil {
						matchTarget = filepath.ToSlash(sub)
					}
				}
				ok, merr := doublestar.Match(pattern, matchTarget)
				if merr != nil {
					return merr
				}
				if ok && a.Exclude != "" {
					if excluded, _ := doublestar.Match(a.Exclude, matchTarget); excluded {
						return nil
					}
				}
				if ok {
					mu.Lock()
					paths = append(paths, relFullSlash)
					mu.Unlock()
				}
				return nil
			})
			if err != nil {
				return agent.ToolResult{}, err
			}
			sort.Strings(paths)
			limit := a.Limit
			if limit <= 0 {
				limit = defaultGlobLimit
			}
			start, end := pageRange(a.Offset, limit, len(paths), maxGlobMatches)
			out := strings.Join(paths[start:end], "\n")
			if end < len(paths) {
				out += fmt.Sprintf("\n[truncated; %d matches; narrow with dir/exclude or pass offset=%d]", len(paths), end)
			}
			return agent.ToolResult{Content: out}, nil
		},
	}
}

func pageRange(offset, limit, total, cap int) (int, int) {
	if limit <= 0 {
		limit = cap
	}
	start := min(max(0, offset), total)
	return start, start + min(limit, cap, total-start)
}

func clipLine(line string) string {
	line = strings.TrimRight(line, "\r")
	runes := []rune(line)
	if len(runes) > maxGrepLineChars {
		return string(runes[:maxGrepLineChars]) + "…"
	}
	return line
}
