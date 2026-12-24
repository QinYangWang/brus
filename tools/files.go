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
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

const (
	maxReadBytes      = 4 << 20 // 4 MiB max file loaded for paginated read
	maxReadPageBytes  = 60 << 10
	defaultReadLines  = 400
	maxReadLimitLines = 2000
	maxWriteBytes     = 1 << 20 // 1 MiB matching durable checkpoint preview limit
	maxListEntries    = 500
)

func Files() map[string]agent.Tool {
	return map[string]agent.Tool{
		"read":  readTool(),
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

func readTool() agent.Tool {
	schema := ai.Schema{
		Name:        "read",
		Description: "Read a UTF-8 file (supports optional 1-based offset and limit line pagination)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":   map[string]any{"type": "string", "description": "Relative file path inside the workspace"},
				"offset": map[string]any{"type": "integer", "description": "Optional 1-based starting line number"},
				"limit":  map[string]any{"type": "integer", "description": "Optional max lines to return (default 400, max 2000)"},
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
			if !filepath.IsLocal(a.Path) {
				return "", errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			info, err := r.Stat(a.Path)
			if err != nil {
				return "", err
			}
			if !info.Mode().IsRegular() {
				return "", errors.New("regular file required")
			}
			f, err := r.Open(a.Path)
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
				return "", errors.New("binary file cannot be read as UTF-8 text")
			}
			s := string(b)
			lines := strings.Split(s, "\n")
			// Backward-compatible fast path for small files read without explicit pagination.
			if a.Offset <= 0 && a.Limit <= 0 && len(b) <= 65536 && len(lines) <= defaultReadLines {
				return s, nil
			}
			offset := a.Offset
			if offset <= 0 {
				offset = 1
			}
			limit := a.Limit
			if limit <= 0 {
				limit = defaultReadLines
			} else if limit > maxReadLimitLines {
				limit = maxReadLimitLines
			}
			total := len(lines)
			if offset > total {
				return fmt.Sprintf("[offset %d exceeds total lines %d]", offset, total), nil
			}
			startIdx := offset - 1
			endIdx := min(startIdx+limit, total)
			var out strings.Builder
			lastLine := offset - 1
			for i := startIdx; i < endIdx; i++ {
				line := fmt.Sprintf("%d: %s\n", i+1, lines[i])
				if out.Len() > 0 && out.Len()+len(line) > maxReadPageBytes {
					break
				}
				out.WriteString(line)
				lastLine = i + 1
			}
			if offset > 1 || lastLine < total {
				fmt.Fprintf(&out, "[lines %d-%d of %d; use offset/limit to read more]", offset, lastLine, total)
			}
			return out.String(), nil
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
				"path": map[string]any{"type": "string", "description": "Relative directory path inside the workspace"},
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
			if !filepath.IsLocal(a.Path) {
				return "", errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			d, err := r.Open(a.Path)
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
				"path":    map[string]any{"type": "string", "description": "Relative file path inside the workspace"},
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
			if !filepath.IsLocal(a.Path) {
				return "", errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			if dir := filepath.Dir(a.Path); dir != "." && dir != "" {
				if err := r.MkdirAll(dir, 0o755); err != nil {
					return "", err
				}
			}
			return replace(ctx, r, a.Path, *a.Content)
		},
	}
}

func editTool() agent.Tool {
	schema := ai.Schema{
		Name:        "edit",
		Description: "Replace a unique text snippet in a file (or all matches when replace_all is true)",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":        map[string]any{"type": "string", "description": "Relative file path inside the workspace"},
				"old":         map[string]any{"type": "string", "description": "Exact existing text to replace"},
				"content":     map[string]any{"type": "string", "description": "Replacement text"},
				"replace_all": map[string]any{"type": "boolean", "description": "Replace every occurrence instead of requiring a unique match"},
			},
			"required":             []string{"path", "old", "content"},
			"additionalProperties": false,
		},
	}
	return agent.Tool{
		Schema: schema,
		Replay: agent.Verify,
		Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a struct {
				Path       string  `json:"path"`
				Old        *string `json:"old"`
				Content    *string `json:"content"`
				ReplaceAll bool    `json:"replace_all"`
			}
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			if a.Path == "" {
				return "", errors.New("missing path")
			}
			if a.Old == nil {
				return "", errors.New("missing old")
			}
			if a.Content == nil {
				return "", errors.New("missing content")
			}
			if !filepath.IsLocal(a.Path) {
				return "", errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			info, err := r.Stat(a.Path)
			if err != nil {
				return "", err
			}
			if !info.Mode().IsRegular() {
				return "", errors.New("regular file required")
			}
			f, err := r.Open(a.Path)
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
			s := string(b)
			if *a.Old == "" {
				return "", errors.New("missing old text")
			}
			n := strings.Count(s, *a.Old)
			if n == 0 {
				return "", errors.New("old text not found")
			}
			if !a.ReplaceAll && n != 1 {
				return "", fmt.Errorf("expected 1 match, found %d (provide more context or set replace_all)", n)
			}
			var updated string
			if a.ReplaceAll {
				updated = strings.ReplaceAll(s, *a.Old, *a.Content)
			} else {
				updated = strings.Replace(s, *a.Old, *a.Content, 1)
			}
			if len(updated) > maxWriteBytes {
				return "", errors.New("content exceeds 1 MiB")
			}
			return replace(ctx, r, a.Path, updated)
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
