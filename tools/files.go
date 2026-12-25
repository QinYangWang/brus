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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

const (
	maxReadBytes      = 4 << 20 // 4 MiB max file loaded for paginated read
	maxReadPageBytes  = 24 << 10
	defaultReadLines  = 200
	maxReadLimitLines = 2000
	maxWriteBytes     = 1 << 20 // 1 MiB matching durable checkpoint preview limit
	maxListEntries    = 500
)

// CoreOptions configures the minimalist 4-tool Pi-style core toolset.
type CoreOptions struct {
	SkillsDirs []string
}

// Core returns the 4-tool set (read, write, edit, bash) when OS sandboxing is
// available (or BRUS_SHELL=1). On platforms without a shell sandbox it falls
// back to read, write, edit, list, glob, and grep so search remains usable.
func Core(opts CoreOptions) map[string]agent.Tool {
	m := map[string]agent.Tool{
		"read":  readTool(true, opts.SkillsDirs),
		"write": writeTool(),
		"edit":  editTool(),
	}
	if os.Getenv("BRUS_SHELL") != "0" && (os.Getenv("BRUS_SHELL") == "1" || SandboxAvailable()) {
		m["bash"] = Bash()
		return m
	}
	m["list"] = listTool()
	m["glob"] = globTool()
	m["grep"] = grepTool()
	return m
}

func Files() map[string]agent.Tool {
	return map[string]agent.Tool{
		"read":  readTool(false, nil),
		"list":  listTool(),
		"glob":  globTool(),
		"grep":  grepTool(),
		"write": writeTool(),
		"edit":  editTool(),
	}
}

func isBinaryData(b []byte) bool {
	return bytes.IndexByte(b[:min(len(b), 512)], 0) >= 0
}

func normalizeWorkspacePath(root, p string) (string, error) {
	if p == "" {
		return "", errors.New("missing path")
	}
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
	if s, ok := agent.ReadBuiltinSkill(rel); ok {
		return s, nil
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
	if offset > 1 || lastLine < totalLines {
		fmt.Fprintf(&pageBuf, "[lines %d-%d of %d; use offset/limit (next offset=%d) to read more]", offset, lastLine, totalLines, lastLine+1)
	}
	return pageBuf.String(), nil
}

func readTool(allowDir bool, skillsDirs []string) agent.Tool {
	desc := "Read a UTF-8 file (supports optional 1-based offset and limit line pagination)"
	if allowDir {
		desc = "Read a UTF-8 file (offset/limit) or list a directory"
	}
	schema := ai.Schema{
		Name:        "read",
		Description: desc,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":   map[string]any{"type": "string", "description": "Relative or absolute path inside the workspace"},
				"offset": map[string]any{"type": "integer", "description": "Optional 1-based starting line number"},
				"limit":  map[string]any{"type": "integer", "description": "Optional max lines to return (default 200, max 2000)"},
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
				Path   string `json:"path"`
				Offset int    `json:"offset"`
				Limit  int    `json:"limit"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Path == "" {
				return "", errors.New("missing path")
			}
			if strings.HasPrefix(a.Path, "@skills/") && (allowDir || len(skillsDirs) > 0) {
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
			return readFileBounded(f, a.Offset, a.Limit)
		},
	}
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
	schema := ai.Schema{
		Name:        "write",
		Description: "Replace or create a UTF-8 file (creates parent directories as needed)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string", "description": "Relative or absolute file path inside the workspace"},
				"content": map[string]any{"type": "string", "description": "Full file content to write"},
			},
			"required":             []string{"path", "content"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Verify,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				Path    string  `json:"path"`
				Content *string `json:"content"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Path == "" {
				return "", errors.New("missing path")
			}
			if a.Content == nil {
				return "", errors.New("missing content")
			}
			if len(*a.Content) > maxWriteBytes {
				return "", errors.New("content exceeds 1 MiB")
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
			if dir := filepath.Dir(relPath); dir != "." && dir != "" {
				if err := r.MkdirAll(dir, 0o755); err != nil {
					return "", err
				}
			}
			return replace(ctx, r, relPath, *a.Content)
		},
	}
}

type editHunk struct {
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

func prepareEditInput(raw string) (path string, hunks []editHunk, err error) {
	var a struct {
		Path       string          `json:"path"`
		Old        *string         `json:"old"`
		OldText    *string         `json:"oldText"`
		Content    *string         `json:"content"`
		NewText    *string         `json:"newText"`
		ReplaceAll bool            `json:"replace_all"`
		Edits      json.RawMessage `json:"edits"`
	}
	if err = json.Unmarshal([]byte(raw), &a); err != nil {
		return "", nil, err
	}
	path = a.Path
	if len(bytes.TrimSpace(a.Edits)) > 0 && string(bytes.TrimSpace(a.Edits)) != "null" {
		rawEdits := bytes.TrimSpace(a.Edits)
		// Some models emit `edits` as a JSON-encoded string instead of an array.
		if rawEdits[0] == '"' {
			var inner string
			if err = json.Unmarshal(rawEdits, &inner); err != nil {
				return "", nil, err
			}
			rawEdits = bytes.TrimSpace([]byte(inner))
		}
		if len(rawEdits) > 0 && rawEdits[0] == '[' {
			if err = json.Unmarshal(rawEdits, &hunks); err != nil {
				return "", nil, err
			}
		} else if len(rawEdits) > 0 && rawEdits[0] == '{' {
			var single editHunk
			if err = json.Unmarshal(rawEdits, &single); err != nil {
				return "", nil, err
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
			ReplaceAll: a.ReplaceAll,
		})
	}
	return path, hunks, nil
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

type editSpan struct {
	start, end int
	newText    string
}

func editTool() agent.Tool {
	schema := ai.Schema{
		Name:        "edit",
		Description: "Replace exact snippet(s) in a file (single or disjoint edits)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":        map[string]any{"type": "string", "description": "Relative or absolute file path inside the workspace"},
				"old":         map[string]any{"type": "string", "description": "Exact existing text to replace"},
				"content":     map[string]any{"type": "string", "description": "Replacement text"},
				"replace_all": map[string]any{"type": "boolean", "description": "Replace every occurrence instead of requiring a unique match"},
				"edits": map[string]any{
					"type":        "array",
					"description": "One or more disjoint replacements matched against the original file",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"old":         map[string]any{"type": "string"},
							"content":     map[string]any{"type": "string"},
							"replace_all": map[string]any{"type": "boolean"},
						},
						"required":             []string{"old", "content"},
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
			path, hunks, err := prepareEditInput(raw)
			if err != nil {
				return "", err
			}
			if path == "" {
				return "", errors.New("missing path")
			}
			relPath, err := normalizeWorkspacePath(root, path)
			if err != nil {
				return "", err
			}
			if len(hunks) == 0 {
				return "", errors.New("missing old")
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
			if !info.Mode().IsRegular() {
				return "", errors.New("regular file required")
			}
			f, err := r.Open(relPath)
			if err != nil {
				return "", err
			}
			defer f.Close()
			b, err := io.ReadAll(io.LimitReader(f, maxWriteBytes+1))
			if err != nil {
				return "", err
			}
			if len(b) > maxWriteBytes {
				return "", errors.New("file exceeds 1 MiB")
			}

			bom, body := splitBOM(string(b))
			origEOL := detectLineEnding(body)
			base := normalizeToLF(body)

			hasReplaceAll := false
			for _, h := range hunks {
				if h.ReplaceAll {
					hasReplaceAll = true
					break
				}
			}

			var updated string
			firstLine, lastLine, appliedCount := 1, 1, 0

			if hasReplaceAll {
				updated = base
				for i, h := range hunks {
					oldPtr, ok := h.oldStr()
					if !ok || *oldPtr == "" {
						return "", fmt.Errorf("edit %d: missing old text", i+1)
					}
					newPtr, ok := h.newStr()
					if !ok {
						return "", fmt.Errorf("edit %d: missing content", i+1)
					}
					oldNorm := normalizeToLF(*oldPtr)
					newNorm := normalizeToLF(*newPtr)
					n := strings.Count(updated, oldNorm)
					if n == 0 {
						if len(hunks) > 1 {
							return "", fmt.Errorf("edit %d: old text not found", i+1)
						}
						return "", errors.New("old text not found")
					}
					if !h.ReplaceAll && n != 1 {
						return "", fmt.Errorf("expected 1 match, found %d (provide more context or set replace_all)", n)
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
			} else {
				// Pi-style: match every hunk against the original normalized snapshot.
				spans := make([]editSpan, 0, len(hunks))
				for i, h := range hunks {
					oldPtr, ok := h.oldStr()
					if !ok || *oldPtr == "" {
						return "", fmt.Errorf("edit %d: missing old text", i+1)
					}
					newPtr, ok := h.newStr()
					if !ok {
						return "", fmt.Errorf("edit %d: missing content", i+1)
					}
					oldNorm := normalizeToLF(*oldPtr)
					newNorm := normalizeToLF(*newPtr)
					n := strings.Count(base, oldNorm)
					var start, end int
					if n == 1 {
						start = strings.Index(base, oldNorm)
						end = start + len(oldNorm)
					} else if n > 1 {
						return "", fmt.Errorf("expected 1 match, found %d (provide more context or set replace_all)", n)
					} else {
						var fCount int
						start, end, fCount = findFuzzyUniqueSpan(base, oldNorm)
						if fCount == 0 {
							if len(hunks) > 1 {
								return "", fmt.Errorf("edit %d: old text not found", i+1)
							}
							return "", errors.New("old text not found")
						}
						if fCount > 1 {
							return "", fmt.Errorf("expected 1 match, found %d (provide more context or set replace_all)", fCount)
						}
					}
					spans = append(spans, editSpan{start: start, end: end, newText: newNorm})
				}
				sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
				for i := 1; i < len(spans); i++ {
					if spans[i].start < spans[i-1].end {
						return "", errors.New("edits overlap; merge nearby edits into one")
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

			if origEOL == "\r\n" {
				updated = strings.ReplaceAll(updated, "\n", "\r\n")
			}
			finalText := bom + updated
			if len(finalText) > maxWriteBytes {
				return "", errors.New("content exceeds 1 MiB")
			}
			if _, err := replace(ctx, r, relPath, finalText); err != nil {
				return "", err
			}
			return fmt.Sprintf("edited %s (%d replacement(s), lines %d-%d)", relPath, appliedCount, firstLine, lastLine), nil
		},
	}
}

func replace(ctx context.Context, r *os.Root, p, s string) (string, error) {
	mode := fs.FileMode(0600)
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
