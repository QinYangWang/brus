// Package tools implements workspace-scoped operations using os.Root.
package tools

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func Files() map[string]agent.Tool {
	m := map[string]agent.Tool{}
	for name, desc := range map[string]string{"read": "Read a UTF-8 file", "list": "List a directory", "glob": "Match file paths under . using Go path.Match", "grep": "Find literal text in a file", "write": "Replace or create a file", "edit": "Replace exactly one occurrence"} {
		keys := []string{"path"}
		policy := agent.Safe
		switch name {
		case "write":
			keys = append(keys, "content")
			policy = agent.Verify
		case "edit":
			keys = append(keys, "old", "content")
			policy = agent.Verify
		case "grep":
			keys = append(keys, "query")
		}
		props := map[string]any{}
		for _, k := range keys {
			props[k] = map[string]string{"type": "string"}
		}
		schema := ai.Schema{Name: name, Description: desc, Parameters: map[string]any{"type": "object", "properties": props, "required": keys, "additionalProperties": false}}
		m[name] = agent.Tool{Schema: schema, Replay: policy, Execute: func(ctx context.Context, root, raw string) (string, error) {
			var a map[string]string
			if err := json.Unmarshal([]byte(raw), &a); err != nil {
				return "", err
			}
			for _, k := range keys {
				if _, ok := a[k]; !ok {
					return "", errors.New("missing " + k)
				}
			}
			p := a["path"]
			if !filepath.IsLocal(p) {
				return "", errors.New("relative path required")
			}
			r, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer r.Close()
			switch name {
			case "list":
				d, err := r.Open(p)
				if err != nil {
					return "", err
				}
				defer d.Close()
				names, err := d.Readdirnames(500)
				if err == io.EOF {
					err = nil
				}
				return strings.Join(names, "\n"), err
			case "glob":
				var paths []string
				count := 0
				err = fs.WalkDir(r.FS(), ".", func(path string, d fs.DirEntry, e error) error {
					if e != nil {
						return e
					}
					if ctx.Err() != nil {
						return ctx.Err()
					}
					count++
					if count > 20000 || len(paths) >= 500 {
						return fs.SkipAll
					}
					if d.Name() == ".git" && d.IsDir() {
						return fs.SkipDir
					}
					ok, e := filepath.Match(p, path)
					if ok {
						paths = append(paths, path)
					}
					return e
				})
				return strings.Join(paths, "\n"), err
			case "write":
				return replace(ctx, r, p, a["content"])
			}
			info, err := r.Stat(p)
			if err != nil {
				return "", err
			}
			if !info.Mode().IsRegular() {
				return "", errors.New("regular file required")
			}
			f, err := r.Open(p)
			if err != nil {
				return "", err
			}
			defer f.Close()
			b, err := io.ReadAll(io.LimitReader(f, 65537))
			if err != nil {
				return "", err
			}
			if len(b) > 65536 {
				return "", errors.New("file exceeds 64 KiB")
			}
			s := string(b)
			switch name {
			case "edit":
				if a["old"] == "" || strings.Count(s, a["old"]) != 1 {
					return "", errors.New("expected exactly one match")
				}
				return replace(ctx, r, p, strings.Replace(s, a["old"], a["content"], 1))
			case "grep":
				var out strings.Builder
				for i, line := range strings.Split(s, "\n") {
					if strings.Contains(line, a["query"]) {
						fmt.Fprintf(&out, "%d: %s\n", i+1, line)
					}
				}
				return out.String(), nil
			}
			return s, nil
		}}
	}
	return m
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
