// Package tools implements workspace-scoped operations using os.Root.
package tools

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/agent"
)

const (
	maxReadBytes  = 4 << 20
	maxWriteBytes = 1 << 20
)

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

type editItem struct {
	OldText *string `json:"oldText"`
	NewText *string `json:"newText"`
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

func decodeEditItems(raw json.RawMessage) ([]editItem, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	if trimmed[0] == '"' {
		var inner string
		if err := json.Unmarshal(trimmed, &inner); err != nil {
			return nil, err
		}
		return decodeEditItems(json.RawMessage(inner))
	}
	if trimmed[0] == '[' {
		var items []editItem
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	if trimmed[0] == '{' {
		var item editItem
		if err := json.Unmarshal(trimmed, &item); err != nil {
			return nil, err
		}
		return []editItem{item}, nil
	}
	return nil, errors.New("edits must be an array of {oldText, newText} replacements")
}

func prepareEditInput(raw string) (string, []editItem, error) {
	var a struct {
		Path  string          `json:"path"`
		Edits json.RawMessage `json:"edits"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return "", nil, err
	}
	items, err := decodeEditItems(a.Edits)
	if err != nil {
		return "", nil, err
	}
	return a.Path, items, nil
}

func prepareEditArguments(args map[string]any) map[string]any {
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = v
	}
	switch e := out["edits"].(type) {
	case map[string]any:
		out["edits"] = []any{e}
	case string:
		if trimmed := strings.TrimSpace(e); trimmed != "" {
			var v any
			if err := json.Unmarshal([]byte(trimmed), &v); err == nil {
				switch x := v.(type) {
				case []any:
					out["edits"] = x
				case map[string]any:
					out["edits"] = []any{x}
				}
			}
		}
	}
	return out
}

func editTool() agent.Tool {
	return agent.Tool{
		Name:        "edit",
		Description: "Edit a single file using exact text replacement. Every edits[].oldText must match a unique, non-overlapping region of the original file. If two changes affect the same block or nearby lines, merge them into one edit instead of emitting overlapping edits. Do not include large unchanged regions just to connect distant changes.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "Path to the file to edit (relative or absolute)"},
				"edits": map[string]any{
					"type":        "array",
					"description": "One or more targeted replacements. Each edit is matched against the original file, not incrementally. Do not include overlapping or nested edits. If two changes touch the same block or nearby lines, merge them into one edit instead.",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"oldText": map[string]any{
								"type":        "string",
								"description": "Exact text for one targeted replacement. It must be unique in the original file and must not overlap with any other edits[].oldText in the same call.",
							},
							"newText": map[string]any{"type": "string", "description": "Replacement text for this targeted edit."},
						},
						"required": []string{"oldText", "newText"},
					},
				},
			},
			"required": []string{"path", "edits"},
		},
		Replay: agent.Verify,
		Guidelines: []string{
			"Use edit for targeted changes. Batch changes to one file in a single call.",
			"Each edits[].oldText must exactly and uniquely match the original file. Keep matches short and non-overlapping; merge nearby changes without including large unchanged regions.",
		},
		PrepareArguments: prepareEditArguments,
		Execute: func(ctx context.Context, root, raw string, _ func(string)) (agent.ToolResult, error) {
			text, details, err := runEditFile(ctx, root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			return agent.ToolResult{Content: text, Details: details}, nil
		},
	}
}

func runEditFile(ctx context.Context, root, raw string) (string, EditToolDetails, error) {
	path, items, err := prepareEditInput(raw)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	relPath, err := normalizeWorkspacePath(root, path)
	if err != nil {
		return "", EditToolDetails{}, err
	}
	if len(items) == 0 {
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

	finalText, summary, err := planEdit(string(b), items, relPath)
	if err != nil {
		return "", EditToolDetails{}, err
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

func PreviewEdit(original, raw string) (string, error) {
	_, items, err := prepareEditInput(raw)
	if err != nil {
		return "", err
	}
	text, _, err := planEdit(original, items, "")
	return text, err
}

func planEdit(original string, items []editItem, displayPath string) (string, string, error) {
	if len(items) == 0 {
		return "", "", errors.New("Edit tool input is invalid. edits must contain at least one replacement.")
	}
	bom, body := splitBOM(original)
	base := normalizeToLF(body)

	spans := make([]editSpan, 0, len(items))
	for i, item := range items {
		if item.OldText == nil || *item.OldText == "" {
			return "", "", fmt.Errorf("edit %d: missing oldText", i+1)
		}
		if item.NewText == nil {
			return "", "", fmt.Errorf("edit %d: missing newText", i+1)
		}
		oldNorm := normalizeToLF(*item.OldText)
		newNorm := normalizeToLF(*item.NewText)
		n := strings.Count(base, oldNorm)
		var start, end int
		switch {
		case n == 1:
			start = strings.Index(base, oldNorm)
			end = start + len(oldNorm)
		case n > 1:
			return "", "", editAmbiguous(base, oldNorm, n)
		default:
			fCount := 0
			start, end, fCount = findFuzzyUniqueSpan(base, oldNorm)
			if fCount == 0 {
				adjNew, iCount := "", 0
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
				return "", "", fmt.Errorf("expected 1 match, found %d (provide more context)", fCount)
			}
		}
		spans = append(spans, editSpan{start: start, end: end, newText: newNorm})
	}

	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	for i := 1; i < len(spans); i++ {
		if spans[i].start < spans[i-1].end {
			return "", "", errors.New("edits overlap; merge nearby edits into one")
		}
	}
	firstLine := strings.Count(base[:spans[0].start], "\n") + 1
	lastSpan := spans[len(spans)-1]
	lastLine := strings.Count(base[:lastSpan.start], "\n") + 1 + strings.Count(lastSpan.newText, "\n")

	var out strings.Builder
	pos := 0
	for _, sp := range spans {
		out.WriteString(base[pos:sp.start])
		out.WriteString(sp.newText)
		pos = sp.end
	}
	out.WriteString(base[pos:])
	updated := out.String()

	if updated == base {
		label := displayPath
		if label == "" {
			label = "file"
		}
		return "", "", errors.New("No changes made to " + label + ". The replacement produced identical content. This might indicate an issue with special characters or the text not existing as expected.")
	}
	finalBody := updated
	if body != base {
		finalBody = applyReplacementsToOriginal(body, spans)
	}
	finalText := bom + finalBody
	if len(finalText) > maxWriteBytes {
		return "", "", errors.New("content exceeds 1 MiB")
	}
	return finalText, fmt.Sprintf("(%d replacement(s), lines %d-%d)", len(spans), firstLine, lastLine), nil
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
	return fmt.Errorf("expected 1 match, found %d at lines %v; provide more context", n, lines)
}
