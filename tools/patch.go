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
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QinYangWang/brus/agent"
)

// FileDelta holds the exact approved snapshots. Nil denotes a missing file.
type FileDelta struct {
	Path          string
	Before, After *string
	Mode          fs.FileMode
}

// PatchTool accepts a unified text diff or a read-only dry run.
func PatchTool() agent.Tool {
	return agent.Tool{
		Name:        "apply_patch",
		Description: "Apply a unified text diff with --- a/path, +++ b/path and numbered @@ hunks. Use /dev/null for add/delete. Prechecks every file. dry_run previews only.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"patch":   map[string]string{"type": "string"},
				"dry_run": map[string]string{"type": "boolean"},
			},
			"required":             []string{"patch"},
			"additionalProperties": false,
		},
		Replay: agent.Verify,
		Classify: func(raw string) agent.Policy {
			var a struct {
				Dry bool `json:"dry_run"`
			}
			if json.Unmarshal([]byte(raw), &a) == nil && a.Dry {
				return agent.Safe
			}
			return agent.Verify
		},
		Execute: func(ctx context.Context, root, raw string, _ func(string)) (agent.ToolResult, error) {
			if h := runtimeHooks(ctx); h.Patch != nil {
				out, err := h.Patch(ctx)
				return agent.ToolResult{Content: out}, err
			}
			changes, err := PlanPatch(root, raw)
			if err != nil {
				return agent.ToolResult{}, err
			}
			var a struct {
				Dry bool `json:"dry_run"`
			}
			if err = json.Unmarshal([]byte(raw), &a); err != nil {
				return agent.ToolResult{}, err
			}
			if a.Dry {
				return agent.ToolResult{Content: PatchReport(changes)}, nil
			}
			out, err := ApplyChanges(ctx, root, changes)
			return agent.ToolResult{Content: out}, err
		},
	}
}

func patchPath(s, prefix string) (string, error) {
	s, _, _ = strings.Cut(s, "\t")
	if s == "/dev/null" {
		return "", nil
	}
	p := strings.TrimPrefix(s, prefix)
	if !filepath.IsLocal(p) || p == "." || filepath.ToSlash(filepath.Clean(p)) != p || strings.ContainsAny(p, "\\:\x00\r\n") {
		return "", errors.New("invalid relative patch path")
	}
	for _, part := range strings.Split(p, "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".brus") {
			return "", errors.New("protected patch path")
		}
	}
	b, _ := json.Marshal(map[string]string{"path": p})
	if ProtectedPathsGate()(context.Background(), agent.ToolGateInput{ToolName: "edit", Arguments: string(b)}).Decision == agent.GateBlock {
		return "", errors.New("protected patch path")
	}
	return p, nil
}

func current(r *os.Root, path string) (*string, fs.FileMode, error) {
	if !filepath.IsLocal(path) {
		return nil, 0, errors.New("relative path required")
	}
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		st, err := r.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !st.IsDir() {
			return nil, 0, errors.New("expected directory without symlinks")
		}
	}
	st, err := r.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxWriteBytes {
		return nil, 0, errors.New("expected regular file up to 1 MiB")
	}
	f, err := r.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxWriteBytes+1))
	if err != nil || len(b) > maxWriteBytes || !utf8.Valid(b) || isBinaryData(b) {
		return nil, 0, errors.New("expected UTF-8 text up to 1 MiB")
	}
	text := string(b)
	return &text, st.Mode().Perm(), nil
}

var hunkRE = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

func patchBody(lines []string, src string) (string, []string, error) {
	eol := detectLineEnding(src)
	old := strings.SplitAfter(normalizeToLF(src), "\n")
	if old[len(old)-1] == "" {
		old = old[:len(old)-1]
	}
	var out []string
	pos := 0
	invalid := errors.New("invalid unified diff hunk or stale context")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "@@ ") {
		return "", nil, invalid
	}
	for len(lines) > 0 && strings.HasPrefix(lines[0], "@@ ") {
		fields := hunkRE.FindStringSubmatch(lines[0])
		if fields == nil {
			return "", nil, invalid
		}
		var n [4]int
		for i, x := range fields[1:] {
			if x == "" {
				x = "1"
			}
			v, e := strconv.Atoi(x)
			if e != nil || v > maxWriteBytes {
				return "", nil, invalid
			}
			n[i] = v
		}
		start, remove, dest, add := n[0], n[1], n[2], n[3]
		if remove > 0 {
			start--
		}
		if add > 0 {
			dest--
		}
		if start < pos || start > len(old) {
			return "", nil, invalid
		}
		out = append(out, old[pos:start]...)
		pos = start
		if len(out) != dest {
			return "", nil, invalid
		}
		lines = lines[1:]
		for remove > 0 || add > 0 {
			if len(lines) == 0 || len(lines[0]) == 0 {
				return "", nil, invalid
			}
			op, text := lines[0][0], lines[0][1:]+"\n"
			lines = lines[1:]
			if len(lines) > 0 && lines[0] == "\\ No newline at end of file" {
				text = strings.TrimSuffix(text, "\n")
				lines = lines[1:]
			}
			if op != ' ' && op != '+' && op != '-' {
				return "", nil, invalid
			}
			if op != '+' {
				if remove == 0 || pos >= len(old) || old[pos] != text {
					return "", nil, fmt.Errorf("patch context mismatch at line %d", pos+1)
				}
				pos++
				remove--
			}
			if op != '-' {
				if add == 0 {
					return "", nil, invalid
				}
				out = append(out, text)
				add--
			}
		}
	}
	return strings.ReplaceAll(strings.Join(append(out, old[pos:]...), ""), "\n", eol), lines, nil
}

// PlanPatch validates each hunk and snapshots all affected paths before writing.
func PlanPatch(root, raw string) ([]FileDelta, error) {
	var a struct{ Patch string }
	if json.Unmarshal([]byte(raw), &a) != nil || a.Patch == "" || len(a.Patch) > maxWriteBytes || strings.ContainsRune(a.Patch, 0) {
		return nil, errors.New("expected unified patch up to 1 MiB")
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	lines := strings.Split(strings.TrimSuffix(normalizeToLF(a.Patch), "\n"), "\n")
	var changes []FileDelta
	seen := map[string]bool{}
	total := 0
	for len(lines) > 0 {
		for len(lines) > 0 && (strings.HasPrefix(lines[0], "diff --git ") || strings.HasPrefix(lines[0], "index ") || strings.HasPrefix(lines[0], "new file mode 100644") || strings.HasPrefix(lines[0], "deleted file mode ")) {
			lines = lines[1:]
		}
		if len(lines) < 3 || !strings.HasPrefix(lines[0], "--- ") || !strings.HasPrefix(lines[1], "+++ ") {
			return nil, errors.New("expected --- and +++ headers")
		}
		from, err := patchPath(lines[0][4:], "a/")
		if err != nil {
			return nil, err
		}
		to, err := patchPath(lines[1][4:], "b/")
		if err != nil {
			return nil, err
		}
		if from == "" && to == "" {
			return nil, errors.New("missing path")
		}
		var before *string
		var mode fs.FileMode
		src := ""
		if from != "" {
			before, mode, err = current(r, from)
			if err != nil || before == nil {
				return nil, fmt.Errorf("cannot read patch source %s", from)
			}
			src = *before
		}
		after, rest, err := patchBody(lines[2:], src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", from, err)
		}
		lines = rest
		if len(after) > maxWriteBytes || to == "" && after != "" {
			return nil, errors.New("invalid deletion or file too large")
		}
		if from != to && to != "" {
			existing, _, err := current(r, to)
			if err != nil || existing != nil {
				return nil, fmt.Errorf("destination unavailable: %s", to)
			}
			changes = append(changes, FileDelta{to, nil, &after, mode})
		}
		if from != "" {
			d := FileDelta{Path: from, Before: before, Mode: mode}
			if from == to {
				d.After = &after
			}
			changes = append(changes, d)
		}
		total += len(src) + len(after)
		if total > 4<<20 || len(changes) > 32 {
			return nil, errors.New("patch exceeds 32 paths or 4 MiB of snapshots")
		}
	}
	for _, d := range changes {
		k := strings.ToLower(d.Path)
		if seen[k] {
			return nil, errors.New("duplicate patch path")
		}
		seen[k] = true
	}
	return changes, nil
}

func sameText(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
func ChangesMatch(root string, changes []FileDelta) bool {
	r, err := os.OpenRoot(root)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, d := range changes {
		v, _, err := current(r, d.Path)
		if err != nil || !sameText(v, d.After) {
			return false
		}
	}
	return len(changes) > 0
}

func PatchReport(changes []FileDelta) string {
	var b strings.Builder
	for _, d := range changes {
		op := "modify"
		if d.Before == nil {
			op = "add"
		} else if d.After == nil {
			op = "remove"
		}
		fmt.Fprintf(&b, "%s %s\n", op, d.Path)
	}
	return b.String()
}

func storeDelta(ctx context.Context, r *os.Root, d FileDelta) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	prev, _, err := current(r, d.Path)
	if err != nil || !sameText(prev, d.Before) {
		return fmt.Errorf("changed after preview: %s", d.Path)
	}
	if d.After == nil {
		return r.Remove(d.Path)
	}
	if err := r.MkdirAll(filepath.Dir(d.Path), 0755); err != nil {
		return err
	}
	_, err = replaceMode(ctx, r, d.Path, *d.After, d.Mode)
	return err
}

// ApplyChanges checks approved snapshots and compensates in reverse order on failure.
func ApplyChanges(ctx context.Context, root string, changes []FileDelta) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer r.Close()
	for _, d := range changes {
		if p, err := patchPath(d.Path, ""); err != nil || p == "" || p != d.Path {
			return "", errors.New("invalid or protected patch path")
		}
		v, _, err := current(r, d.Path)
		if err != nil || !sameText(v, d.Before) {
			return "", fmt.Errorf("changed after preview: %s", d.Path)
		}
	}
	var notes strings.Builder
	for i, d := range changes {
		if err := storeDelta(ctx, r, d); err != nil {
			for j := i - 1; j >= 0; j-- {
				undo := changes[j]
				undo.Before, undo.After = undo.After, undo.Before
				if rollback := storeDelta(context.WithoutCancel(ctx), r, undo); rollback != nil {
					err = errors.Join(err, fmt.Errorf("rollback incomplete for %s: %w", undo.Path, rollback))
				}
			}
			return "", err
		}
		if d.After != nil {
			if msg := diagnostics(d.Path, *d.After); msg != "" {
				notes.WriteString(d.Path + msg + "\n")
			}
		}
	}
	return PatchReport(changes) + notes.String(), nil
}
