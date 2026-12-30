// Package tools implements workspace-scoped operations using os.Root.
package tools

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

const (
	maxReadBytes      = 4 << 20 // 4 MiB max file loaded for paginated read
	maxReadPageBytes  = 16 << 10
	defaultReadLines  = 200
	maxReadLimitLines = 2000
	maxWriteBytes     = 1 << 20 // 1 MiB matching durable checkpoint preview limit
	maxListEntries    = 500
)

// CoreOptions configures the Pi-style 4-tool core set.
type CoreOptions struct {
	SkillsDirs []string
	// PiBuiltins adds Pi's grep, find, and ls built-ins alongside Core's default set.
	PiBuiltins bool
	// Bash optionally overrides bash timeout defaults and caps when bash is enabled.
	Bash *BashOptions
}

// Core returns Brus's default 5-tool set (read, write, edit, bash, web_fetch).
// Set PiBuiltins to also expose grep, find, and ls, or BRUS_SHELL=0 to substitute
// non-shell search/listing tools (grep, find, ls plus list/glob aliases) for bash.
func Core(opts CoreOptions) map[string]agent.Tool {
	m := map[string]agent.Tool{
		"read":      readTool(true, opts.SkillsDirs),
		"write":     writeTool(),
		"edit":      editTool(),
		"web_fetch": WebFetch(),
	}
	if os.Getenv("BRUS_SHELL") != "0" {
		m["bash"] = Bash()
		if opts.PiBuiltins {
			m["read"] = piReadTool(true, opts.SkillsDirs)
			m["write"] = piWriteTool()
			m["edit"] = piEditTool()
			m["bash"] = piBashTool(opts)
			m["grep"] = piGrepTool()
			m["find"] = piFindTool()
			m["ls"] = piLsTool()
		}
		return m
	}
	m["list"] = listTool()
	m["glob"] = globTool()
	m["grep"] = grepTool()
	m["find"] = piFindTool()
	m["ls"] = piLsTool()
	if opts.PiBuiltins {
		m["read"] = piReadTool(true, opts.SkillsDirs)
		m["write"] = piWriteTool()
		m["edit"] = piEditTool()
		m["grep"] = piGrepTool()
	}
	return m
}

func Files() map[string]agent.Tool {
	return map[string]agent.Tool{
		"read":  readTool(false, nil),
		"list":  listTool(),
		"ls":    piLsTool(),
		"glob":  globTool(),
		"find":  piFindTool(),
		"grep":  grepTool(),
		"write": writeTool(),
		"edit":  editTool(),
	}
}

func isBinaryData(b []byte) bool {
	return bytes.IndexByte(b[:min(len(b), 512)], 0) >= 0
}

func expandWorkspacePathPrefix(p string) string {
	if strings.HasPrefix(p, "file://") {
		if u, err := url.Parse(p); err == nil && u.Path != "" {
			if decoded, derr := url.PathUnescape(u.Path); derr == nil {
				p = decoded
			} else {
				p = u.Path
			}
		}
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func normalizeWorkspacePath(root, p string) (string, error) {
	if p == "" {
		return "", errors.New("missing path")
	}
	p = expandWorkspacePathPrefix(p)
	if !filepath.IsAbs(p) {
		if !filepath.IsLocal(p) {
			return "", errors.New("path must stay within workspace")
		}
		return p, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	cleanP := filepath.Clean(p)
	if rel, err := filepath.Rel(absRoot, cleanP); err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return rel, nil
	}
	// Handle symlinked root prefixes (e.g. macOS /var vs /private/var) without
	// dereferencing the final path element so escaping file symlinks stay caught
	// by os.OpenRoot.
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		if rel, err := filepath.Rel(realRoot, cleanP); err == nil && (rel == "." || filepath.IsLocal(rel)) {
			return rel, nil
		}
		if realDir, err := filepath.EvalSymlinks(filepath.Dir(cleanP)); err == nil {
			cand := filepath.Join(realDir, filepath.Base(cleanP))
			if rel, err := filepath.Rel(realRoot, cand); err == nil && (rel == "." || filepath.IsLocal(rel)) {
				return rel, nil
			}
		}
	}
	return "", errors.New("path must stay within workspace")
}

func openSkillFile(root string, skillsDirs []string, virtualPath string) (string, error) {
	rel := strings.TrimPrefix(virtualPath, "@skills/")
	if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", errors.New("invalid skill path")
	}
	searchDirs := make([]string, 0, len(skillsDirs)+2)
	if strings.TrimSpace(root) != "" {
		searchDirs = append(searchDirs,
			filepath.Join(root, ".brus", "skills"),
			filepath.Join(root, ".agents", "skills"),
		)
	}
	searchDirs = append(searchDirs, skillsDirs...)
	for _, dir := range searchDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		r, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		st, err := r.Stat(rel)
		if err != nil {
			r.Close()
			continue
		}
		if !st.Mode().IsRegular() {
			r.Close()
			return "", errors.New("regular file required")
		}
		f, err := r.Open(rel)
		if err != nil {
			r.Close()
			return "", err
		}
		b, err := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
		f.Close()
		r.Close()
		if err != nil {
			return "", err
		}
		if len(b) > maxReadBytes {
			return "", errors.New("file exceeds 4 MiB")
		}
		if isBinaryData(b) {
			return "", errors.New("binary file cannot be read as UTF-8 text")
		}
		return string(b), nil
	}
	return "", errors.New("skill file not found")
}

func listRootDir(r *os.Root, path string) (string, error) {
	d, err := r.Open(path)
	if err != nil {
		return "", err
	}
	defer d.Close()
	entries, err := d.ReadDir(maxListEntries + 1)
	if err != nil && err != io.EOF {
		return "", err
	}
	truncated := len(entries) > maxListEntries
	if truncated {
		entries = entries[:maxListEntries]
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	sort.Strings(names)
	out := strings.Join(names, "\n")
	if truncated {
		out += fmt.Sprintf("\n[truncated at %d entries]", maxListEntries)
	}
	return out, nil
}

func readFileBounded(src io.Reader, reqOffset, reqLimit int) (string, error) {
	br := bufio.NewReaderSize(src, 32<<10)
	peek, err := br.Peek(min(512, 32<<10))
	if err != nil && err != io.EOF && err != bufio.ErrBufferFull {
		return "", err
	}
	if isBinaryData(peek) {
		return "", errors.New("binary file cannot be read as UTF-8 text")
	}

	rawFastPath := reqOffset <= 0 && reqLimit <= 0
	offset := reqOffset
	if offset <= 0 {
		offset = 1
	}
	limit := reqLimit
	if limit <= 0 {
		limit = defaultReadLines
	} else if limit > maxReadLimitLines {
		limit = maxReadLimitLines
	}
	startLine := offset
	endLine := offset + limit // exclusive

	var (
		rawBuf       strings.Builder
		pageBuf      strings.Builder
		totalBytes   int
		totalLines   int
		lastLine     = offset - 1
		pageStopped  bool
		hadTrailing  bool
		seenAnyBytes bool
	)

	lineNo := 0
	for {
		chunk, rerr := br.ReadString('\n')
		if len(chunk) > 0 {
			seenAnyBytes = true
			totalBytes += len(chunk)
			if totalBytes > maxReadBytes {
				return "", errors.New("file exceeds 4 MiB")
			}
			hadTrailing = strings.HasSuffix(chunk, "\n")
			lineNo++
			totalLines = lineNo
			lineText := strings.TrimSuffix(chunk, "\n")

			if rawFastPath && totalBytes <= maxReadPageBytes && totalLines <= defaultReadLines {
				rawBuf.WriteString(chunk)
			} else {
				rawFastPath = false
			}

			if !pageStopped && lineNo >= startLine && lineNo < endLine {
				numbered := fmt.Sprintf("%d: %s\n", lineNo, lineText)
				if pageBuf.Len() > 0 && pageBuf.Len()+len(numbered) > maxReadPageBytes {
					pageStopped = true
				} else {
					pageBuf.WriteString(numbered)
					lastLine = lineNo
				}
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return "", rerr
		}
	}
	// Match strings.Split(s, "\n") line counting semantics for files ending in '\n'.
	if !seenAnyBytes {
		totalLines = 1
	} else if hadTrailing {
		totalLines++
		if !pageStopped && totalLines >= startLine && totalLines < endLine {
			numbered := fmt.Sprintf("%d: \n", totalLines)
			if pageBuf.Len() == 0 || pageBuf.Len()+len(numbered) <= maxReadPageBytes {
				pageBuf.WriteString(numbered)
				lastLine = totalLines
			}
		}
	}

	if rawFastPath && totalBytes <= maxReadPageBytes && totalLines <= defaultReadLines {
		return rawBuf.String(), nil
	}
	if offset > totalLines {
		return fmt.Sprintf("[offset %d exceeds total lines %d]", offset, totalLines), nil
	}
	// An explicit range or symbol is complete when the requested lines fit.
	if reqLimit > 0 && lastLine-offset+1 == reqLimit {
		return pageBuf.String(), nil
	}
	if lastLine < totalLines {
		fmt.Fprintf(&pageBuf, "[lines %d-%d of %d; use offset/limit (next offset=%d) to read more]", offset, lastLine, totalLines, lastLine+1)
	}
	return pageBuf.String(), nil
}

type readSection struct {
	Path   string `json:"path"`
	Symbol string `json:"symbol"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

func readTool(allowDir bool, skillsDirs []string) agent.Tool {
	desc := "Read UTF-8 file"
	props := map[string]any{
		"path":   map[string]string{"type": "string", "description": "Workspace path"},
		"offset": map[string]string{"type": "integer", "description": "First line (1-based)"},
		"limit":  map[string]string{"type": "integer", "description": "Lines (default 200, max 2000, 16 KiB page)"},
	}
	if allowDir {
		desc = "Read a UTF-8 file or list a directory"
	} else {
		desc = "Read UTF-8 source. Pass paths to read multiple files or symbol for a Go declaration."
		props["symbol"] = map[string]string{"type": "string", "description": "Go declaration name, e.g. Run or *Engine.Run. Omit offset and limit."}
		props["numbered"] = map[string]any{"type": "boolean"}
		props["paths"] = map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "maxItems": 12}
	}
	return agent.Tool{
		Schema: ai.Schema{Name: "read", Description: desc, Parameters: map[string]any{
			"type": "object", "properties": props, "additionalProperties": false,
		}},
		Replay: agent.Safe,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				readSection
				Numbered bool
				Paths    []string
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if allowDir || len(a.Paths) == 0 {
				if allowDir && len(a.Paths) > 0 {
					return "", errors.New("paths is not supported by core read")
				}
				return readOne(root, a.readSection, a.Numbered, allowDir, skillsDirs)
			}
			if a.Path != "" || a.Symbol != "" {
				return "", errors.New("choose one of path or paths")
			}
			if len(a.Paths) > 12 {
				return "", errors.New("use 1 to 12 paths")
			}
			var out strings.Builder
			seen := map[string]bool{}
			for _, p := range a.Paths {
				if err := ctx.Err(); err != nil {
					return "", err
				}
				if seen[p] {
					continue
				}
				seen[p] = true
				text, err := readOne(root, readSection{Path: p, Offset: a.Offset, Limit: a.Limit}, a.Numbered, allowDir, skillsDirs)
				if err != nil {
					text = "error: " + err.Error()
				}
				label := fmt.Sprintf("%q", p)
				if out.Len()+len(text)+len(label)+10 > 32<<10 {
					fmt.Fprintf(&out, "[batch truncated before %s]", label)
					break
				}
				fmt.Fprintf(&out, "--- %s ---\n%s\n", label, text)
			}
			return out.String(), nil
		},
	}
}

func readOne(root string, a readSection, numbered, allowDir bool, skillsDirs []string) (string, error) {
	if a.Symbol != "" && (a.Offset != 0 || a.Limit != 0 || !strings.HasSuffix(a.Path, ".go") || strings.HasPrefix(a.Path, "@skills/")) {
		return "", errors.New("symbol requires one workspace Go path without offset or limit")
	}
	if numbered && a.Offset == 0 {
		a.Offset = 1
	}
	if a.Path == "" {
		return "", errors.New("missing path")
	}
	if strings.HasPrefix(a.Path, "@skills/") {
		s, err := openSkillFile(root, skillsDirs, a.Path)
		if err != nil {
			return "", err
		}
		return readFileBounded(strings.NewReader(s), a.Offset, a.Limit)
	}
	relPath, err := normalizeWorkspacePath(root, a.Path)
	if err != nil {
		return "", err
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
	if allowDir && info.IsDir() {
		return listRootDir(r, relPath)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("regular file required")
	}
	f, err := r.Open(relPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if a.Symbol != "" {
		src, e := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
		if e != nil {
			return "", e
		}
		if len(src) > maxReadBytes {
			return "", errors.New("file exceeds 4 MiB")
		}
		first, last, e := symbolRange(relPath, src, a.Symbol)
		if e != nil {
			return "", e
		}
		return readFileBounded(bytes.NewReader(src), first, last-first+1)
	}
	return readFileBounded(f, a.Offset, a.Limit)
}

func listTool() agent.Tool {
	schema := ai.Schema{
		Name:        "list",
		Description: "List entries in a workspace directory (sorted, with trailing / for directories)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "Relative or absolute directory path inside the workspace"},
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
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Path == "" {
				return "", errors.New("missing path")
			}
			relPath, err := normalizeWorkspacePath(root, a.Path)
			if err != nil {
				return "", err
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			d, err := r.Open(relPath)
			if err != nil {
				return "", err
			}
			defer d.Close()
			entries, err := d.ReadDir(maxListEntries + 1)
			if err != nil && err != io.EOF {
				return "", err
			}
			truncated := len(entries) > maxListEntries
			if truncated {
				entries = entries[:maxListEntries]
			}
			names := make([]string, 0, len(entries))
			for _, ent := range entries {
				name := ent.Name()
				if ent.IsDir() {
					name += "/"
				}
				names = append(names, name)
			}
			sort.Strings(names)
			out := strings.Join(names, "\n")
			if truncated {
				out += fmt.Sprintf("\n[truncated at %d entries]", maxListEntries)
			}
			return out, nil
		},
	}
}

func writeTool() agent.Tool {
	return writeToolWithSchema("Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories (1 MiB limit, workspace paths only).", nil, false)
}

func writeToolWithSchema(description string, guidelines []string, richDetails bool) agent.Tool {
	schema := ai.Schema{
		Name:        "write",
		Description: description,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string", "description": "Path to the file to write (relative or absolute)"},
				"content": map[string]any{"type": "string", "description": "Content to write to the file"},
			},
			"required":             []string{"path", "content"},
			"additionalProperties": false,
		},
	}
	run := func(ctx context.Context, root, raw string) (agent.ToolResult, error) {
		var a struct {
			Path    string  `json:"path"`
			Content *string `json:"content"`
		}
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return agent.ToolResult{}, err
		}
		if a.Path == "" {
			return agent.ToolResult{}, errors.New("missing path")
		}
		if a.Content == nil {
			return agent.ToolResult{}, errors.New("missing content")
		}
		if len(*a.Content) > maxWriteBytes {
			return agent.ToolResult{}, errors.New("content exceeds 1 MiB")
		}
		relPath, err := normalizeWorkspacePath(root, a.Path)
		if err != nil {
			return agent.ToolResult{}, err
		}
		r, err := os.OpenRoot(root)
		if err != nil {
			return agent.ToolResult{}, err
		}
		defer r.Close()
		mu := fileMutationMutex(root, relPath)
		mu.Lock()
		defer mu.Unlock()
		if dir := filepath.Dir(relPath); dir != "." && dir != "" {
			if err := r.MkdirAll(dir, 0o755); err != nil {
				return agent.ToolResult{}, err
			}
		}
		if _, err := replace(ctx, r, relPath, *a.Content); err != nil {
			return agent.ToolResult{}, err
		}
		text := fmt.Sprintf("saved %s (%d bytes)", relPath, len(*a.Content)) + diagnosticsWithRoot(r, relPath, *a.Content)
		return agent.ToolResult{
			Text: text,
			Details: map[string]any{
				"path":  relPath,
				"bytes": len(*a.Content),
			},
		}, nil
	}
	t := agent.Tool{
		Schema:     schema,
		Replay:     agent.Verify,
		Guidelines: guidelines,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			res, err := run(ctx, root, raw)
			return res.Text, err
		},
	}
	t.ExecuteRich = func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
		if !richDetails {
			text, err := t.Execute(ctx, root, raw)
			return agent.ToolResult{Text: text, Content: text}, err
		}
		return run(ctx, root, raw)
	}
	return t
}

type editHunk struct {
	StartLine  int     `json:"start_line"`
	Old        *string `json:"old"`
	OldText    *string `json:"oldText"`
	Content    *string `json:"content"`
	NewText    *string `json:"newText"`
	ReplaceAll bool    `json:"replace_all"`
}

func (h editHunk) oldStr() (*string, bool) {
	if h.Old != nil {
		return h.Old, true
	}
	if h.OldText != nil {
		return h.OldText, true
	}
	return nil, false
}

func (h editHunk) newStr() (*string, bool) {
	if h.Content != nil {
		return h.Content, true
	}
	if h.NewText != nil {
		return h.NewText, true
	}
	return nil, false
}

func prepareEditInput(raw string) (path string, hunks []editHunk, format bool, err error) {
	var a struct {
		Path       string          `json:"path"`
		Old        *string         `json:"old"`
		OldText    *string         `json:"oldText"`
		Content    *string         `json:"content"`
		NewText    *string         `json:"newText"`
		ReplaceAll bool            `json:"replace_all"`
		Format     bool            `json:"format"`
		StartLine  int             `json:"start_line"`
		Edits      json.RawMessage `json:"edits"`
	}
	if err = json.Unmarshal([]byte(raw), &a); err != nil {
		return "", nil, false, err
	}
	format = a.Format
	path = a.Path
	if len(bytes.TrimSpace(a.Edits)) > 0 && string(bytes.TrimSpace(a.Edits)) != "null" {
		rawEdits := bytes.TrimSpace(a.Edits)
		// Some models emit `edits` as a JSON-encoded string instead of an array.
		if rawEdits[0] == '"' {
			var inner string
			if err = json.Unmarshal(rawEdits, &inner); err != nil {
				return "", nil, false, err
			}
			rawEdits = bytes.TrimSpace([]byte(inner))
		}
		if len(rawEdits) > 0 && rawEdits[0] == '[' {
			if err = json.Unmarshal(rawEdits, &hunks); err != nil {
				return "", nil, false, err
			}
		} else if len(rawEdits) > 0 && rawEdits[0] == '{' {
			var single editHunk
			if err = json.Unmarshal(rawEdits, &single); err != nil {
				return "", nil, false, err
			}
			hunks = []editHunk{single}
		}
	}
	if a.Old != nil || a.OldText != nil || a.Content != nil || a.NewText != nil {
		hunks = append(hunks, editHunk{
			Old:        a.Old,
			OldText:    a.OldText,
			Content:    a.Content,
			NewText:    a.NewText,
			ReplaceAll: a.ReplaceAll, StartLine: a.StartLine,
		})
	}
	return path, hunks, format, nil
}

func splitBOM(s string) (bom, body string) {
	if strings.HasPrefix(s, "\ufeff") {
		return "\ufeff", s[len("\ufeff"):]
	}
	return "", s
}

func detectLineEnding(s string) string {
	if strings.Contains(s, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func normalizeToLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

var fuzzyCharReplacer = strings.NewReplacer(
	"\u2018", "'", "\u2019", "'", "\u201A", "'", "\u201B", "'",
	"\u201C", `"`, "\u201D", `"`, "\u201E", `"`, "\u201F", `"`,
	"\u2010", "-", "\u2011", "-", "\u2012", "-", "\u2013", "-", "\u2014", "-", "\u2015", "-", "\u2212", "-",
	"\u00A0", " ", "\u2002", " ", "\u2003", " ", "\u2004", " ", "\u2005", " ",
	"\u2006", " ", "\u2007", " ", "\u2008", " ", "\u2009", " ", "\u200A", " ",
	"\u202F", " ", "\u205F", " ", "\u3000", " ",
)

func normalizeFuzzyLine(line string) string {
	return strings.TrimRight(fuzzyCharReplacer.Replace(line), " \t")
}

func findFuzzyUniqueSpan(base, oldText string) (start, end int, count int) {
	baseLines := strings.Split(base, "\n")
	oldLines := strings.Split(oldText, "\n")
	if len(oldLines) == 0 || len(oldLines) > len(baseLines) {
		return 0, 0, 0
	}
	normBase := make([]string, len(baseLines))
	for i, l := range baseLines {
		normBase[i] = normalizeFuzzyLine(l)
	}
	normOld := make([]string, len(oldLines))
	for i, l := range oldLines {
		normOld[i] = normalizeFuzzyLine(l)
	}
	lineStarts := make([]int, len(baseLines))
	off := 0
	for i, l := range baseLines {
		lineStarts[i] = off
		off += len(l) + 1
	}
	matchLine := -1
	for i := 0; i <= len(normBase)-len(normOld); i++ {
		ok := true
		for j := range normOld {
			if normBase[i+j] != normOld[j] {
				ok = false
				break
			}
		}
		if ok {
			count++
			if count == 1 {
				matchLine = i
			}
		}
	}
	if count != 1 {
		return 0, 0, count
	}
	start = lineStarts[matchLine]
	lastIdx := matchLine + len(normOld) - 1
	end = lineStarts[lastIdx] + len(baseLines[lastIdx])
	return start, end, 1
}

func splitLeadingIndent(line string) (indent, core string) {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[:i], normalizeFuzzyLine(line[i:])
}

// findUniformIndentUniqueSpan matches a 3+ line hunk whose non-empty lines all
// differ from the file by the exact same leading-whitespace prefix (e.g. off by
// one tab level) and re-indents newText by that exact delta when unique.
func findUniformIndentUniqueSpan(base, oldText, newText string) (start, end int, adjustedNew string, count int) {
	baseLines := strings.Split(base, "\n")
	oldLines := strings.Split(oldText, "\n")
	if len(oldLines) < 3 || len(oldLines) > len(baseLines) {
		return 0, 0, "", 0
	}
	oldIndents := make([]string, len(oldLines))
	oldCores := make([]string, len(oldLines))
	nonEmpty := 0
	for i, l := range oldLines {
		oldIndents[i], oldCores[i] = splitLeadingIndent(l)
		if oldCores[i] != "" {
			nonEmpty++
		}
	}
	if nonEmpty < 2 {
		return 0, 0, "", 0
	}
	baseIndents := make([]string, len(baseLines))
	baseCores := make([]string, len(baseLines))
	lineStarts := make([]int, len(baseLines))
	off := 0
	for i, l := range baseLines {
		baseIndents[i], baseCores[i] = splitLeadingIndent(l)
		lineStarts[i] = off
		off += len(l) + 1
	}

	matchLine := -1
	matchAdd := ""
	matchDrop := ""
	for i := 0; i <= len(baseLines)-len(oldLines); i++ {
		coreOK := true
		for j := range oldLines {
			if baseCores[i+j] != oldCores[j] {
				coreOK = false
				break
			}
		}
		if !coreOK {
			continue
		}
		first := -1
		for j := range oldLines {
			if oldCores[j] != "" {
				first = j
				break
			}
		}
		bInd, oInd := baseIndents[i+first], oldIndents[first]
		addPrefix, dropPrefix := "", ""
		switch {
		case len(bInd) > len(oInd) && strings.HasSuffix(bInd, oInd):
			addPrefix = bInd[:len(bInd)-len(oInd)]
		case len(oInd) > len(bInd) && strings.HasSuffix(oInd, bInd):
			dropPrefix = oInd[:len(oInd)-len(bInd)]
		default:
			continue
		}
		uniform := true
		for j := range oldLines {
			if oldCores[j] == "" {
				continue
			}
			if addPrefix != "" && baseIndents[i+j] != addPrefix+oldIndents[j] {
				uniform = false
				break
			}
			if dropPrefix != "" && oldIndents[j] != dropPrefix+baseIndents[i+j] {
				uniform = false
				break
			}
		}
		if !uniform {
			continue
		}
		count++
		if count == 1 {
			matchLine = i
			matchAdd = addPrefix
			matchDrop = dropPrefix
		}
	}
	if count != 1 {
		return 0, 0, "", count
	}

	newLines := strings.Split(newText, "\n")
	adj := make([]string, len(newLines))
	for i, l := range newLines {
		if strings.TrimSpace(l) == "" {
			adj[i] = ""
			continue
		}
		if matchAdd != "" {
			adj[i] = matchAdd + l
		} else if matchDrop != "" {
			if !strings.HasPrefix(l, matchDrop) {
				return 0, 0, "", 0
			}
			adj[i] = strings.TrimPrefix(l, matchDrop)
		} else {
			adj[i] = l
		}
	}
	start = lineStarts[matchLine]
	lastIdx := matchLine + len(oldLines) - 1
	end = lineStarts[lastIdx] + len(baseLines[lastIdx])
	return start, end, strings.Join(adj, "\n"), 1
}

type editSpan struct {
	start, end int
	newText    string
}

type EditToolDetails struct {
	Diff             string `json:"diff"`
	Patch            string `json:"patch"`
	FirstChangedLine int    `json:"firstChangedLine,omitempty"`
}

func editTool() agent.Tool {
	schema := ai.Schema{
		Name:        "edit",
		Description: "Replace exact snippet(s) in a file",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":        map[string]any{"type": "string", "description": "Workspace file path"},
				"old":         map[string]any{"type": "string", "description": "Exact text to replace"},
				"oldText":     map[string]any{"type": "string", "description": "Alias of old (Pi canonical)"},
				"content":     map[string]any{"type": "string", "description": "Replacement text"},
				"newText":     map[string]any{"type": "string", "description": "Alias of content (Pi canonical)"},
				"replace_all": map[string]any{"type": "boolean", "description": "Replace all occurrences"},
				"edits": map[string]any{
					"type":        "array",
					"description": "Disjoint replacements against the original file",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"old":     map[string]any{"type": "string", "description": "Exact text to replace (or oldText)"},
							"content": map[string]any{"type": "string", "description": "Replacement text (or newText)"},
							"oldText": map[string]any{"type": "string", "description": "Exact text for one targeted replacement"},
							"newText": map[string]any{"type": "string", "description": "Replacement text for this targeted edit"},
						},
						"additionalProperties": false,
					},
				},
			},
			"required":             []string{"path"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Verify,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			text, _, err := runEditFile(ctx, root, raw)
			return text, err
		},
		ExecuteRich: func(ctx context.Context, root, raw string, _ ai.Emit) (agent.ToolResult, error) {
			text, details, err := runEditFile(ctx, root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			return agent.ToolResult{Text: text, Content: text, Details: details}, nil
		},
	}
}

func runEditFile(ctx context.Context, root, raw string) (string, EditToolDetails, error) {
	path, hunks, doFormat, err := prepareEditInput(raw)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	if path == "" {
		return "", EditToolDetails{}, errors.New("missing path")
	}
	relPath, err := normalizeWorkspacePath(root, path)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	if len(hunks) == 0 {
		return "", EditToolDetails{}, errors.New("Edit tool input is invalid. edits must contain at least one replacement.")
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	defer r.Close()
	mu := fileMutationMutex(root, relPath)
	mu.Lock()
	defer mu.Unlock()
	info, err := r.Stat(relPath)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	if !info.Mode().IsRegular() {
		return "", EditToolDetails{}, errors.New("regular file required")
	}
	f, err := r.Open(relPath)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxWriteBytes+1))
	if err != nil {
		return "", EditToolDetails{}, err
	}
	if len(b) > maxWriteBytes {
		return "", EditToolDetails{}, errors.New("file exceeds 1 MiB")
	}

	finalText, summary, err := planEdit(string(b), hunks, relPath, doFormat)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	if doFormat {
		finalText, err = formatEditedText(relPath, finalText)
		if err != nil {
			return "", EditToolDetails{}, err
		}
	}
	original := string(b)
	details := computeEditDiffDetails(relPath, original, finalText)
	if _, err := replace(ctx, r, relPath, finalText); err != nil {
		return "", EditToolDetails{}, err
	}
	return "edited " + relPath + " " + summary + diagnosticsWithRoot(r, relPath, finalText), details, nil
}

func splitLinesKeepEnds(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.SplitAfter(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func writeDiffLine(b *strings.Builder, prefix byte, line string) {
	b.WriteByte(prefix)
	b.WriteString(line)
	if !strings.HasSuffix(line, "\n") {
		b.WriteString("\n\\ No newline at end of file\n")
	}
}

func replace(ctx context.Context, r *os.Root, p, s string) (string, error) {
	return replaceMode(ctx, r, p, s, 0600)
}

var fileMutationLocks [64]sync.Mutex

func fileMutationMutex(root, relPath string) *sync.Mutex {
	key := relPath
	if absRoot, err := filepath.Abs(root); err == nil {
		key = filepath.Join(absRoot, relPath)
	}
	if resolved, err := filepath.EvalSymlinks(key); err == nil {
		key = resolved
	}
	var h uint32 = 2166136261
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return &fileMutationLocks[h%uint32(len(fileMutationLocks))]
}

func replaceMode(ctx context.Context, r *os.Root, p, s string, mode fs.FileMode) (string, error) {
	if mode == 0 {
		mode = 0600
	}
	if st, e := r.Lstat(p); e == nil {
		if !st.Mode().IsRegular() {
			return "", errors.New("regular file required")
		}
		mode = st.Mode().Perm()
	} else if !errors.Is(e, fs.ErrNotExist) {
		return "", e
	}
	tmp := filepath.Join(filepath.Dir(p), ".brus-"+rand.Text())
	f, e := r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if e != nil {
		return "", e
	}
	defer r.Remove(tmp)
	_, e = f.WriteString(s)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return "", e
	}
	if closeErr != nil {
		return "", closeErr
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if e = r.Rename(tmp, p); e != nil {
		return "", e
	}
	return "saved " + p, nil
}

// PreviewEdit shares parsing, matching and normalization with the actual writer.
func PreviewEdit(original, raw string) (string, error) {
	path, hunks, doFormat, err := prepareEditInput(raw)
	if err != nil {
		return "", err
	}
	text, _, err := planEdit(original, hunks, path, doFormat)
	if err != nil {
		return "", err
	}
	if doFormat {
		return formatEditedText(path, text)
	}
	return text, nil
}

func formatEditedText(path, text string) (string, error) {
	if !strings.HasSuffix(strings.ToLower(path), ".go") {
		return "", errors.New("format is supported for .go files only")
	}
	bom, body := splitBOM(text)
	origEOL := detectLineEnding(body)
	formatted, err := format.Source([]byte(normalizeToLF(body)))
	if err != nil {
		return "", fmt.Errorf("gofmt: %w", err)
	}
	out := string(formatted)
	if origEOL == "\r\n" {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if len(bom)+len(out) > maxWriteBytes {
		return "", errors.New("formatted content exceeds 1 MiB")
	}
	return bom + out, nil
}
func planEdit(original string, hunks []editHunk, path string, doFormat bool) (string, string, error) {
	if len(hunks) == 0 {
		return "", "", errors.New("missing old")
	}
	bom, body := splitBOM(original)
	base := normalizeToLF(body)

	hasReplaceAll := false
	for _, h := range hunks {
		if h.ReplaceAll {
			hasReplaceAll = true
			break
		}
	}

	var updated string
	var replacements []editSpan
	firstLine, lastLine, appliedCount := 1, 1, 0

	if hasReplaceAll {
		for _, h := range hunks {
			if h.StartLine != 0 {
				return "", "", errors.New("start_line incompatible with replace_all batch")
			}
		}
		updated = base
		for i, h := range hunks {
			oldPtr, ok := h.oldStr()
			if !ok || *oldPtr == "" {
				return "", "", fmt.Errorf("edit %d: missing old text", i+1)
			}
			newPtr, ok := h.newStr()
			if !ok {
				return "", "", fmt.Errorf("edit %d: missing content", i+1)
			}
			oldNorm := normalizeToLF(*oldPtr)
			newNorm := normalizeToLF(*newPtr)
			n := strings.Count(updated, oldNorm)
			if n == 0 {
				return "", "", editMiss(i, base, oldNorm)
			}
			if !h.ReplaceAll && n != 1 {
				return "", "", editAmbiguous(base, oldNorm, n)
			}
			idx := strings.Index(updated, oldNorm)
			if appliedCount == 0 && idx >= 0 {
				firstLine = strings.Count(updated[:idx], "\n") + 1
				lastLine = firstLine + strings.Count(newNorm, "\n")
			}
			if h.ReplaceAll {
				updated = strings.ReplaceAll(updated, oldNorm, newNorm)
				appliedCount += n
			} else {
				updated = strings.Replace(updated, oldNorm, newNorm, 1)
				appliedCount++
			}
		}
		replacements = spansFromBaseDiff(base, updated)
	} else {
		// Pi-style: match every hunk against the original normalized snapshot.
		spans := make([]editSpan, 0, len(hunks))
		for i, h := range hunks {
			oldPtr, ok := h.oldStr()
			if !ok || *oldPtr == "" {
				return "", "", fmt.Errorf("edit %d: missing old text", i+1)
			}
			newPtr, ok := h.newStr()
			if !ok {
				return "", "", fmt.Errorf("edit %d: missing content", i+1)
			}
			oldNorm := normalizeToLF(*oldPtr)
			newNorm := normalizeToLF(*newPtr)
			if h.StartLine < 0 {
				return "", "", errors.New("invalid start_line")
			}
			if h.StartLine > 0 {
				offset := 0
				for line := 1; line < h.StartLine; line++ {
					at := strings.IndexByte(base[offset:], '\n')
					if at < 0 {
						return "", "", editMiss(i, base, oldNorm)
					}
					offset += at + 1
				}
				line, _, _ := strings.Cut(base[offset:], "\n")
				pos := strings.Index(base[offset:], oldNorm)
				if pos < 0 || pos > len(line) || (pos < len(line) && strings.Contains(line[pos+1:], oldNorm)) {
					return "", "", editMiss(i, base, oldNorm)
				}
				spans = append(spans, editSpan{offset + pos, offset + pos + len(oldNorm), newNorm})
				continue
			}
			n := strings.Count(base, oldNorm)
			var start, end int
			if n == 1 {
				start = strings.Index(base, oldNorm)
				end = start + len(oldNorm)
			} else if n > 1 {
				return "", "", editAmbiguous(base, oldNorm, n)
			} else {
				var fCount int
				start, end, fCount = findFuzzyUniqueSpan(base, oldNorm)
				if fCount == 0 {
					var iCount int
					var adjNew string
					start, end, adjNew, iCount = findUniformIndentUniqueSpan(base, oldNorm, newNorm)
					if iCount == 1 {
						newNorm = adjNew
						fCount = 1
					} else if iCount > 1 {
						return "", "", fmt.Errorf("expected 1 match, found %d indentation-shifted matches (provide more context)", iCount)
					}
				}
				if fCount == 0 {
					return "", "", editMiss(i, base, oldNorm)
				}
				if fCount > 1 {
					return "", "", fmt.Errorf("expected 1 match, found %d (provide more context or set replace_all)", fCount)
				}
			}
			spans = append(spans, editSpan{start: start, end: end, newText: newNorm})
		}
		replacements = spans
		sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
		for i := 1; i < len(spans); i++ {
			if spans[i].start < spans[i-1].end {
				return "", "", errors.New("edits overlap; merge nearby edits into one")
			}
		}
		firstLine = strings.Count(base[:spans[0].start], "\n") + 1
		lastSpan := spans[len(spans)-1]
		lastLine = strings.Count(base[:lastSpan.start], "\n") + 1 + strings.Count(lastSpan.newText, "\n")
		appliedCount = len(spans)

		var out strings.Builder
		pos := 0
		for _, sp := range spans {
			out.WriteString(base[pos:sp.start])
			out.WriteString(sp.newText)
			pos = sp.end
		}
		out.WriteString(base[pos:])
		updated = out.String()
	}

	if updated == base && !doFormat {
		return "", "", errors.New("No changes made to " + path + ". The replacement produced identical content. This might indicate an issue with special characters or the text not existing as expected.")
	}
	finalBody := updated
	if body != base {
		finalBody = applyReplacementsToOriginal(body, replacements)
	}
	finalText := bom + finalBody
	if len(finalText) > maxWriteBytes {
		return "", "", errors.New("content exceeds 1 MiB")
	}

	return finalText, fmt.Sprintf("(%d replacement(s), lines %d-%d)", appliedCount, firstLine, lastLine) + shortDiff(base, updated), nil
}
func shortDiff(a, b string) string {
	old, newLines := strings.Split(a, "\n"), strings.Split(b, "\n")
	i := 0
	for i < min(len(old), len(newLines)) && old[i] == newLines[i] {
		i++
	}
	for min(len(old), len(newLines)) > i && old[len(old)-1] == newLines[len(newLines)-1] {
		old = old[:len(old)-1]
		newLines = newLines[:len(newLines)-1]
	}
	var buf strings.Builder
	for _, part := range []struct {
		sign  string
		lines []string
	}{{"-", old[i:]}, {"+", newLines[i:]}} {
		for _, line := range part.lines[:min(len(part.lines), 4)] {
			fmt.Fprintf(&buf, "\n%s %s", part.sign, clipLine(line))
		}
		if len(part.lines) > 4 {
			buf.WriteString("\n…")
		}
	}
	return buf.String()
}
func editMiss(i int, base, old string) error {
	const (
		maxCandidates = 3
		blockLines    = 16
		maxLineChars  = 140
	)
	baseLines := strings.Split(base, "\n")
	oldLines := strings.Split(strings.TrimSuffix(old, "\n"), "\n")
	wh := min(max(len(oldLines), 1), blockLines)
	baseTrim := make([]string, len(baseLines))
	for n, line := range baseLines {
		baseTrim[n] = strings.ToLower(strings.TrimSpace(normalizeFuzzyLine(line)))
	}
	oldTrim := make([]string, len(oldLines))
	for n, line := range oldLines {
		oldTrim[n] = strings.ToLower(strings.TrimSpace(normalizeFuzzyLine(line)))
	}
	words := strings.Fields(oldTrim[0])

	type candidate struct{ start, score int }
	var found []candidate
	for s := 0; s < len(baseTrim); s++ {
		score := 0
		for j := 0; j < wh && s+j < len(baseTrim); j++ {
			no := oldTrim[min(j, len(oldTrim)-1)]
			if no != "" && baseTrim[s+j] == no {
				score += 10
			}
		}
		for _, w := range words[:min(6, len(words))] {
			if len(w) >= 2 && strings.Contains(baseTrim[s], w) {
				score++
			}
		}
		if score > 0 {
			found = append(found, candidate{s, score})
		}
	}
	if len(found) == 0 {
		return fmt.Errorf("edit %d: old text not found; read numbered lines and retry", i+1)
	}
	sort.Slice(found, func(a, b int) bool {
		if found[a].score != found[b].score {
			return found[a].score > found[b].score
		}
		return found[a].start < found[b].start
	})
	var picked []int
	for _, c := range found {
		overlap := false
		for _, p := range picked {
			if c.start < p+wh && p < c.start+wh {
				overlap = true
				break
			}
		}
		if !overlap {
			picked = append(picked, c.start)
			if len(picked) == maxCandidates {
				break
			}
		}
	}
	// Present candidates in document order so line numbers read top-to-bottom.
	sort.Ints(picked)
	var b strings.Builder
	fmt.Fprintf(&b, "edit %d: old text not found; closest match blocks:", i+1)
	for k, start := range picked {
		end := min(len(baseLines), start+wh, start+blockLines)
		fmt.Fprintf(&b, "\ncandidate %d (lines %d-%d):", k+1, start+1, end)
		for n := start; n < end; n++ {
			line := []rune(clipLine(baseLines[n]))
			if len(line) > maxLineChars {
				line = line[:maxLineChars]
			}
			fmt.Fprintf(&b, "\n%d: %s", n+1, string(line))
		}
	}
	return errors.New(b.String())
}
func editAmbiguous(base, old string, n int) error {
	var lines []int
	offset := 0
	for len(lines) < min(n, 5) {
		i := strings.Index(base[offset:], old)
		if i < 0 {
			break
		}
		offset += i
		lines = append(lines, strings.Count(base[:offset], "\n")+1)
		offset += len(old)
	}
	return fmt.Errorf("expected 1 match, found %d at lines %v; provide more context, start_line or replace_all", n, lines)
}
