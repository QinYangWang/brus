package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"github.com/bmatcuk/doublestar/v4"
	"github.com/charlievieth/fastwalk"
	ignore "github.com/sabhiram/go-gitignore"
)

const (
	maxGlobMatches   = 500
	maxGrepMatches   = 200
	maxGrepFileBytes = 2 << 20 // 2 MiB per file during directory grep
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
	schema := ai.Schema{
		Name:        "glob",
		Description: "Match file paths under the workspace using doublestar glob syntax (supports ** and {a,b}, respects .gitignore)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "Glob pattern such as **/*.go or src/**/*.{ts,tsx}"},
				"dir":  map[string]any{"type": "string", "description": "Optional relative subdirectory to search under (default .)"},
			},
			"required":             []string{"path"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				Path string `json:"path"`
				Dir  string `json:"dir"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Path == "" {
				return "", errors.New("missing path")
			}
			pattern := filepath.ToSlash(a.Path)
			if !doublestar.ValidatePattern(pattern) {
				return "", errors.New("invalid glob pattern")
			}
			relDir := a.Dir
			if relDir == "" {
				relDir = "."
			}
			if !filepath.IsLocal(relDir) {
				return "", errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			if st, err := r.Stat(relDir); err != nil || !st.IsDir() {
				if err != nil {
					return "", err
				}
				return "", errors.New("search path is not a directory")
			}
			realRoot, err := filepath.EvalSymlinks(root)
			if err != nil {
				return "", err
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
				if ok {
					mu.Lock()
					paths = append(paths, relFullSlash)
					mu.Unlock()
				}
				return nil
			})
			if err != nil {
				return "", err
			}
			sort.Strings(paths)
			truncated := len(paths) > maxGlobMatches
			if truncated {
				paths = paths[:maxGlobMatches]
			}
			out := strings.Join(paths, "\n")
			if truncated {
				out += fmt.Sprintf("\n[truncated at %d matches]", maxGlobMatches)
			}
			return out, nil
		},
	}
}

type grepMatch struct {
	file string
	line int
	text string
}

func grepTool() agent.Tool {
	schema := ai.Schema{
		Name:        "grep",
		Description: "Search for literal text or regex in a file or recursively across a directory (respects .gitignore, skips binary files)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":   map[string]any{"type": "string", "description": "Search text or regular expression"},
				"path":    map[string]any{"type": "string", "description": "Optional relative file or directory path (default .)"},
				"include": map[string]any{"type": "string", "description": "Optional glob filter for directory search, e.g. *.go or **/*.ts"},
				"regex":   map[string]any{"type": "boolean", "description": "Treat query as a regular expression (default false)"},
			},
			"required":             []string{"query"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				Query   string `json:"query"`
				Path    string `json:"path"`
				Include string `json:"include"`
				Regex   bool   `json:"regex"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Query == "" {
				return "", errors.New("missing query")
			}
			relPath := a.Path
			if relPath == "" {
				relPath = "."
			}
			if !filepath.IsLocal(relPath) {
				return "", errors.New("relative path required")
			}
			var re *regexp.Regexp
			if a.Regex {
				var err error
				re, err = regexp.Compile(a.Query)
				if err != nil {
					return "", fmt.Errorf("invalid regex: %w", err)
				}
			}
			matchLine := func(line string) bool {
				if re != nil {
					return re.MatchString(line)
				}
				return strings.Contains(line, a.Query)
			}

			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			info, err := r.Stat(relPath)
			if err != nil {
				return "", err
			}
			// Single-file mode preserves `line: text` format for compatibility.
			if info.Mode().IsRegular() {
				f, err := r.Open(relPath)
				if err != nil {
					return "", err
				}
				defer f.Close()
				b, err := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
				if err != nil {
					return "", err
				}
				if len(b) > maxReadBytes {
					return "", errors.New("file exceeds 4 MiB")
				}
				if isBinaryData(b) {
					return "", errors.New("binary file cannot be searched")
				}
				var out strings.Builder
				count := 0
				for i, line := range strings.Split(string(b), "\n") {
					if matchLine(line) {
						fmt.Fprintf(&out, "%d: %s\n", i+1, clipLine(line))
						count++
						if count >= maxGrepMatches {
							fmt.Fprintf(&out, "[truncated at %d matches]", maxGrepMatches)
							break
						}
					}
				}
				return out.String(), nil
			}
			if !info.IsDir() {
				return "", errors.New("regular file or directory required")
			}

			includePat := filepath.ToSlash(a.Include)
			if includePat != "" && !doublestar.ValidatePattern(includePat) {
				return "", errors.New("invalid include glob pattern")
			}

			realRoot, err := filepath.EvalSymlinks(root)
			if err != nil {
				return "", err
			}
			searchAbs := realRoot
			if relPath != "." {
				searchAbs = filepath.Join(realRoot, relPath)
			}
			gi := newGitIgnoreStack(realRoot)

			fileCh := make(chan string, 128)
			var mu sync.Mutex
			var matches []grepMatch
			workers := min(max(runtime.NumCPU(), 2), 8)
			var wg sync.WaitGroup
			for range workers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for relSlash := range fileCh {
						if ctx.Err() != nil {
							continue
						}
						f, err := r.Open(filepath.FromSlash(relSlash))
						if err != nil {
							continue
						}
						b, err := io.ReadAll(io.LimitReader(f, maxGrepFileBytes+1))
						f.Close()
						if err != nil || len(b) > maxGrepFileBytes || isBinaryData(b) {
							continue
						}
						lines := strings.Split(string(b), "\n")
						var local []grepMatch
						for i, line := range lines {
							if matchLine(line) {
								local = append(local, grepMatch{file: relSlash, line: i + 1, text: clipLine(line)})
								if len(local) >= maxGrepMatches {
									break
								}
							}
						}
						if len(local) > 0 {
							mu.Lock()
							matches = append(matches, local...)
							mu.Unlock()
						}
					}
				}()
			}

			conf := fastwalk.Config{Follow: false}
			walkErr := fastwalk.Walk(&conf, searchAbs, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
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
				relSlash := filepath.ToSlash(relFull)
				if d.IsDir() {
					if d.Name() == ".git" {
						return fs.SkipDir
					}
					if relSlash != "." && gi.isIgnored(relSlash, true) {
						return fs.SkipDir
					}
					if relSlash != "." {
						gi.loadDir(realRoot, relSlash)
					}
					return nil
				}
				if gi.isIgnored(relSlash, false) {
					return nil
				}
				if includePat != "" {
					ok, merr := doublestar.Match(includePat, relSlash)
					if merr != nil {
						return merr
					}
					if !ok {
						ok, _ = doublestar.Match(includePat, d.Name())
					}
					if !ok {
						return nil
					}
				}
				fileCh <- relSlash
				return nil
			})
			close(fileCh)
			wg.Wait()
			if walkErr != nil {
				return "", walkErr
			}
			sort.Slice(matches, func(i, j int) bool {
				if matches[i].file != matches[j].file {
					return matches[i].file < matches[j].file
				}
				return matches[i].line < matches[j].line
			})
			truncated := len(matches) > maxGrepMatches
			if truncated {
				matches = matches[:maxGrepMatches]
			}
			var out strings.Builder
			for _, m := range matches {
				fmt.Fprintf(&out, "%s:%d: %s\n", m.file, m.line, m.text)
			}
			if truncated {
				fmt.Fprintf(&out, "[truncated at %d matches]", maxGrepMatches)
			}
			return out.String(), nil
		},
	}
}

func clipLine(line string) string {
	line = strings.TrimRight(line, "\r")
	runes := []rune(line)
	if len(runes) > maxGrepLineChars {
		return string(runes[:maxGrepLineChars]) + "…"
	}
	return line
}
