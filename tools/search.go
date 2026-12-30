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
	defaultGlobLimit   = 100
	maxGlobMatches     = 500
	defaultGrepLimit   = 50
	maxGrepMatches     = 200
	maxGrepOutputBytes = 16 << 10
	maxGrepFileBytes   = 2 << 20 // 2 MiB per file during directory grep
	maxGrepLineChars   = 300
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
				"path":    map[string]any{"type": "string", "description": "Glob pattern such as **/*.go or src/**/*.{ts,tsx}"},
				"exclude": map[string]string{"type": "string", "description": "Optional glob to exclude"},
				"offset":  map[string]string{"type": "integer", "description": "Matches to skip"},
				"limit":   map[string]string{"type": "integer", "description": "Max paths to return (default 100, max 500)"},
				"dir":     map[string]any{"type": "string", "description": "Optional relative subdirectory to search under (default .)"},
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
				Path          string `json:"path"`
				Dir           string `json:"dir"`
				Exclude       string
				Offset, Limit int
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Path == "" {
				return "", errors.New("missing path")
			}
			pattern := filepath.ToSlash(a.Path)
			if !doublestar.ValidatePattern(pattern) || !doublestar.ValidatePattern(a.Exclude) {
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
				return "", err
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
			return out, nil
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

type grepFile struct {
	path  string
	count int
}

type lineWindow struct{ lo, hi int }

func writeGrepWindows(out *strings.Builder, lines []string, matched []int, context int, prefix string) {
	if len(matched) == 0 || len(lines) == 0 {
		return
	}
	isMatch := make([]bool, len(lines))
	var windows []lineWindow
	for _, m := range matched {
		if m < 0 || m >= len(lines) {
			continue
		}
		isMatch[m] = true
		lo, hi := max(0, m-context), min(len(lines)-1, m+context)
		if len(windows) > 0 && lo <= windows[len(windows)-1].hi+1 {
			windows[len(windows)-1].hi = max(windows[len(windows)-1].hi, hi)
		} else {
			windows = append(windows, lineWindow{lo, hi})
		}
	}
	for wi, w := range windows {
		if wi > 0 {
			out.WriteString("--\n")
		}
		for n := w.lo; n <= w.hi; n++ {
			marker := "-"
			if isMatch[n] {
				marker = ":"
			}
			fmt.Fprintf(out, "%s%d%s %s\n", prefix, n+1, marker, clipLine(lines[n]))
		}
	}
}
func grepTool() agent.Tool {
	schema := ai.Schema{
		Name:        "grep",
		Description: "Search literal text or regex. Use context for surrounding lines.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"mode":    map[string]any{"type": "string", "enum": []string{"lines", "files", "count"}},
				"offset":  map[string]string{"type": "integer", "description": "Matches to skip, or files in files/count mode"},
				"limit":   map[string]string{"type": "integer", "description": "Max matches/files (default 50, max 200; 16 KiB output cap)"},
				"context": map[string]string{"type": "integer", "description": "Lines on each side, 0 to 5 (overlapping context windows are merged)"},
				"query":   map[string]any{"type": "string", "description": "Search text or regular expression"},
				"pattern": map[string]any{"type": "string", "description": "Alias of query (Pi canonical)"},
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
				Mode                   string
				Offset, Limit, Context int
				Query                  string `json:"query"`
				Pattern                string `json:"pattern"`
				Path                   string `json:"path"`
				Include                string `json:"include"`
				Regex                  bool   `json:"regex"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			a.Context = min(5, max(0, a.Context))
			a.Offset = max(0, a.Offset)
			if a.Limit <= 0 {
				a.Limit = defaultGrepLimit
			}
			a.Limit = min(a.Limit, maxGrepMatches)
			if a.Query == "" {
				a.Query = a.Pattern
			}
			if a.Query == "" {
				return "", errors.New("missing query")
			}
			relPath := a.Path
			if relPath == "" {
				relPath = "."
			}
			relPath, err := normalizeWorkspacePath(root, relPath)
			if err != nil {
				return "", err
			}
			relPath = filepath.Clean(relPath)
			var re *regexp.Regexp
			if a.Regex {
				var err error
				re, err = regexp.Compile(a.Query)
				if err != nil {
					return "", fmt.Errorf("invalid regex: %w", err)
				}
			}
			writePage := func(out *strings.Builder, _ []byte, lines []string, matched []int, prefix string) {
				writeGrepWindows(out, lines, matched, a.Context, prefix)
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
				var matched []int
				lines := strings.Split(string(b), "\n")
				for i, line := range lines {
					if matchLine(line) {
						if count >= a.Offset && count-a.Offset < a.Limit {
							matched = append(matched, i)
						}
						count++
					}
				}
				if a.Mode == "count" {
					return fmt.Sprintf("%s: %d", relPath, count), nil
				}
				if a.Mode == "files" && count > 0 {
					return relPath, nil
				}
				emitted := 0
				byteTruncated := false
				if a.Context == 0 {
					// Materialize match-by-match to enforce maxGrepOutputBytes accurately.
					for _, idx := range matched {
						var block strings.Builder
						writePage(&block, b, lines, []int{idx}, "")
						if out.Len() > 0 && out.Len()+block.Len() > maxGrepOutputBytes {
							byteTruncated = true
							break
						}
						out.WriteString(block.String())
						emitted++
					}
				} else {
					var chunk []int
					for _, idx := range matched {
						if len(chunk) > 0 && idx > chunk[len(chunk)-1]+a.Context*2+1 {
							var block strings.Builder
							if out.Len() > 0 {
								block.WriteString("--\n")
							}
							writePage(&block, b, lines, chunk, "")
							if out.Len() > 0 && out.Len()+block.Len() > maxGrepOutputBytes {
								byteTruncated = true
								break
							}
							out.WriteString(block.String())
							emitted += len(chunk)
							chunk = chunk[:0]
						}
						chunk = append(chunk, idx)
					}
					if !byteTruncated && len(chunk) > 0 {
						var block strings.Builder
						if out.Len() > 0 {
							block.WriteString("--\n")
						}
						writePage(&block, b, lines, chunk, "")
						if out.Len() > 0 && out.Len()+block.Len() > maxGrepOutputBytes {
							byteTruncated = true
						} else {
							out.WriteString(block.String())
							emitted += len(chunk)
						}
					}
				}
				if byteTruncated || count-a.Offset > a.Limit {
					nextOff := a.Offset + emitted
					if !byteTruncated {
						nextOff = a.Offset + a.Limit
					}
					fmt.Fprintf(&out, "[truncated; %d matches; narrow query or pass offset=%d]", count, nextOff)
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
			var matches []grepFile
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
						count := 0
						for _, line := range lines {
							if matchLine(line) {
								count++
							}
						}
						if count > 0 {
							mu.Lock()
							matches = append(matches, grepFile{relSlash, count})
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
				if d.Type().IsRegular() {
					fileCh <- relSlash
				}
				return nil
			})
			close(fileCh)
			wg.Wait()
			if walkErr != nil {
				return "", walkErr
			}
			sort.Slice(matches, func(i, j int) bool { return matches[i].path < matches[j].path })
			var out strings.Builder
			total := 0
			for _, m := range matches {
				total += m.count
			}
			byFile := a.Mode == "count" || a.Mode == "files"
			size := total
			if byFile {
				size = len(matches)
			}
			start, end := pageRange(a.Offset, a.Limit, size, maxGrepMatches)
			// Keep only counts during the parallel scan. Materialize the requested page.
			emitted := 0
			byteTruncated := false
			if byFile {
				for _, m := range matches[start:end] {
					var line string
					if a.Mode == "files" {
						line = m.path + "\n"
					} else {
						line = fmt.Sprintf("%s: %d\n", m.path, m.count)
					}
					if out.Len() > 0 && out.Len()+len(line) > maxGrepOutputBytes {
						byteTruncated = true
						break
					}
					out.WriteString(line)
					emitted++
				}
			} else {
				index := 0
				for _, m := range matches {
					if index >= end || byteTruncated {
						break
					}
					if index+m.count <= start {
						index += m.count
						continue
					}
					if ctx.Err() != nil {
						return "", ctx.Err()
					}
					f, e := r.Open(filepath.FromSlash(m.path))
					if e != nil {
						return "", e
					}
					data, e := io.ReadAll(io.LimitReader(f, maxGrepFileBytes+1))
					f.Close()
					if e != nil || len(data) > maxGrepFileBytes || isBinaryData(data) {
						return "", errors.New("search files changed; retry")
					}
					lines := strings.Split(string(data), "\n")
					var matched []int
					pos := index
					for n, line := range lines {
						if matchLine(line) {
							if pos >= start && pos < end {
								matched = append(matched, n)
							}
							pos++
						}
					}
					index = pos
					if len(matched) == 0 {
						continue
					}
					var block strings.Builder
					writePage(&block, data, lines, matched, m.path+":")
					if out.Len()+block.Len() > maxGrepOutputBytes {
						// Fit as many individual matches from this file as remain in budget.
						fitAny := false
						for _, idx := range matched {
							var oneBlock strings.Builder
							writePage(&oneBlock, data, lines, []int{idx}, m.path+":")
							if out.Len() > 0 && out.Len()+oneBlock.Len() > maxGrepOutputBytes {
								break
							}
							out.WriteString(oneBlock.String())
							emitted++
							fitAny = true
						}
						if !fitAny && out.Len() == 0 {
							out.WriteString(block.String())
							emitted += len(matched)
						}
						byteTruncated = true
						break
					}
					out.WriteString(block.String())
					emitted += len(matched)
				}
			}
			if byteTruncated || end < size {
				nextOff := start + emitted
				if !byteTruncated {
					nextOff = end
				}
				fmt.Fprintf(&out, "[truncated; %d matches in %d files; narrow with path/include or mode=files/count; next offset=%d]", total, len(matches), nextOff)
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
