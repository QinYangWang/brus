package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/QinYangWang/brus/agent"
	"github.com/QinYangWang/brus/ai"
)

func diagnostics(path, text string) string {
	switch filepath.Ext(path) {
	case ".go":
		if _, err := parser.ParseFile(token.NewFileSet(), path, text, parser.SkipObjectResolution); err != nil {
			return "\nsyntax: " + err.Error()
		}
		if b, err := format.Source([]byte(text)); err == nil && string(b) != text {
			return "\ngofmt: formatting differs (set format:true to apply)"
		}
	case ".json":
		if !json.Valid([]byte(text)) {
			return "\nsyntax: invalid JSON"
		}
	}
	return ""
}

var goUniverseIdents = map[string]bool{
	"any": true, "bool": true, "byte": true, "comparable": true,
	"complex64": true, "complex128": true, "error": true, "float32": true, "float64": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"rune": true, "string": true, "uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"true": true, "false": true, "iota": true, "nil": true,
	"append": true, "cap": true, "clear": true, "close": true, "complex": true, "copy": true, "delete": true,
	"imag": true, "len": true, "make": true, "max": true, "min": true, "new": true, "panic": true, "print": true, "println": true, "real": true, "recover": true,
}

type pkgFuncArity struct {
	minArgs   int
	variadic  bool
	sig       string
	ambiguous bool
}

func parseFuncArity(d *ast.FuncDecl) pkgFuncArity {
	count := 0
	variadic := false
	var params []string
	if d.Type != nil && d.Type.Params != nil {
		for _, field := range d.Type.Params.List {
			typeStr := types.ExprString(field.Type)
			if _, ok := field.Type.(*ast.Ellipsis); ok {
				variadic = true
			}
			n := len(field.Names)
			if n == 0 {
				n = 1
				params = append(params, typeStr)
			} else {
				var names []string
				for _, id := range field.Names {
					names = append(names, id.Name)
				}
				params = append(params, strings.Join(names, ", ")+" "+typeStr)
			}
			count += n
		}
	}
	minArgs := count
	if variadic && minArgs > 0 {
		minArgs--
	}
	return pkgFuncArity{
		minArgs:  minArgs,
		variadic: variadic,
		sig:      fmt.Sprintf("func %s(%s)", d.Name.Name, strings.Join(params, ", ")),
	}
}

// diagnosticsWithRoot runs fast, zero-subprocess sibling-file AST checks on Go edits/writes
// to immediately catch external `package <pkg>_test` unqualified symbol references and
// same-package top-level function call arity mismatches before running `go test`.
func diagnosticsWithRoot(r *os.Root, relPath, text string) string {
	base := diagnostics(relPath, text)
	if r == nil || filepath.Ext(relPath) != ".go" || strings.HasPrefix(base, "\nsyntax:") {
		return base
	}
	fset := token.NewFileSet()
	targetFile, err := parser.ParseFile(fset, relPath, text, 0)
	if err != nil || targetFile == nil || targetFile.Name == nil {
		return base
	}
	dir := filepath.Dir(relPath)
	if dir == "" {
		dir = "."
	}
	d, err := r.Open(dir)
	if err != nil {
		return base
	}
	entries, err := d.ReadDir(64)
	d.Close()
	if err != nil {
		return base
	}

	targetBase := filepath.Base(relPath)
	targetPkg := targetFile.Name.Name
	isTestTarget := strings.HasSuffix(targetBase, "_test.go")
	basePkg := ""
	pkgDecls := map[string]map[string]bool{}
	pkgFuncs := map[string]map[string]pkgFuncArity{}

	recordFile := func(f *ast.File, isTestFile bool) {
		if f == nil || f.Name == nil {
			return
		}
		p := f.Name.Name
		if basePkg == "" && !strings.HasSuffix(p, "_test") {
			basePkg = p
		}
		if pkgDecls[p] == nil {
			pkgDecls[p] = map[string]bool{}
		}
		if pkgFuncs[p] == nil {
			pkgFuncs[p] = map[string]pkgFuncArity{}
		}
		for _, decl := range f.Decls {
			switch gd := decl.(type) {
			case *ast.FuncDecl:
				if gd.Recv == nil && gd.Name != nil {
					if isTestFile && !isTestTarget {
						continue
					}
					pkgDecls[p][gd.Name.Name] = true
					ar := parseFuncArity(gd)
					if prev, exists := pkgFuncs[p][gd.Name.Name]; exists {
						if prev.minArgs != ar.minArgs || prev.variadic != ar.variadic {
							prev.ambiguous = true
							pkgFuncs[p][gd.Name.Name] = prev
						}
					} else {
						pkgFuncs[p][gd.Name.Name] = ar
					}
				}
			case *ast.GenDecl:
				if isTestFile && !isTestTarget {
					continue
				}
				for _, sp := range gd.Specs {
					switch v := sp.(type) {
					case *ast.TypeSpec:
						if v.Name != nil {
							pkgDecls[p][v.Name.Name] = true
						}
					case *ast.ValueSpec:
						for _, id := range v.Names {
							pkgDecls[p][id.Name] = true
						}
					}
				}
			}
		}
	}

	recordFile(targetFile, isTestTarget)
	scanned := 0
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || name == targetBase || !strings.HasSuffix(name, ".go") {
			continue
		}
		if !isTestTarget && strings.HasSuffix(name, "_test.go") {
			continue
		}
		if scanned >= 40 {
			break
		}
		sibPath := name
		if dir != "." {
			sibPath = filepath.Join(dir, name)
		}
		f, oerr := r.Open(sibPath)
		if oerr != nil {
			continue
		}
		src, rerr := io.ReadAll(io.LimitReader(f, 512<<10))
		f.Close()
		if rerr != nil {
			continue
		}
		scanned++
		if sf, perr := parser.ParseFile(token.NewFileSet(), sibPath, src, parser.SkipObjectResolution); perr == nil {
			recordFile(sf, strings.HasSuffix(name, "_test.go"))
		}
	}

	var notes []string
	// 1. External test package (`package foo_test`) referencing bare symbols from `package foo`.
	if basePkg != "" && targetPkg == basePkg+"_test" {
		var missing []string
		seen := map[string]bool{}
		for _, id := range targetFile.Unresolved {
			if id == nil || seen[id.Name] || goUniverseIdents[id.Name] || pkgDecls[targetPkg][id.Name] {
				continue
			}
			if pkgDecls[basePkg][id.Name] && ast.IsExported(id.Name) {
				seen[id.Name] = true
				missing = append(missing, id.Name)
			}
		}
		if len(missing) > 0 {
			shown := missing[:min(len(missing), 4)]
			notes = append(notes, fmt.Sprintf("package %s references unqualified %s from package %s (use package %s or import and qualify as %s.%s)",
				targetPkg, strings.Join(shown, ", "), basePkg, basePkg, basePkg, shown[0]))
		}
	}

	// Map local import aliases pointing to basePkg for qualified arity checks in `package foo_test`.
	baseImportAliases := map[string]bool{}
	if basePkg != "" && targetPkg == basePkg+"_test" {
		for _, imp := range targetFile.Imports {
			if imp.Path == nil {
				continue
			}
			p := strings.Trim(imp.Path.Value, `"`)
			if p == basePkg || strings.HasSuffix(p, "/"+basePkg) {
				alias := basePkg
				if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
					alias = imp.Name.Name
				}
				baseImportAliases[alias] = true
			}
		}
	}

	unresolvedPos := map[token.Pos]bool{}
	for _, id := range targetFile.Unresolved {
		if id != nil {
			unresolvedPos[id.Pos()] = true
		}
	}

	// 2. Top-level function call arity check against same-package / base-package declarations.
	seenCalls := map[string]bool{}
	ast.Inspect(targetFile, func(n ast.Node) bool {
		if len(notes) >= 3 {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var fn pkgFuncArity
		var found bool
		var callName string
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			// Skip local variables/parameters shadowing top-level functions.
			if !unresolvedPos[fun.Pos()] && (fun.Obj == nil || fun.Obj.Kind != ast.Fun) {
				return true
			}
			fn, found = pkgFuncs[targetPkg][fun.Name]
			callName = fun.Name
		case *ast.SelectorExpr:
			if xid, ok := fun.X.(*ast.Ident); ok && unresolvedPos[xid.Pos()] && baseImportAliases[xid.Name] && fun.Sel != nil {
				fn, found = pkgFuncs[basePkg][fun.Sel.Name]
				callName = xid.Name + "." + fun.Sel.Name
			}
		}
		if !found || fn.ambiguous || seenCalls[callName] {
			return true
		}
		// Multi-value forwarding f(g()) passes 1 CallExpr argument for >1 params.
		if len(call.Args) == 1 && fn.minArgs > 1 {
			if _, isCall := call.Args[0].(*ast.CallExpr); isCall {
				return true
			}
		}
		got := len(call.Args)
		if call.Ellipsis.IsValid() {
			if !fn.variadic {
				seenCalls[callName] = true
				notes = append(notes, fmt.Sprintf("call %s(...) uses '...' on non-variadic %s", callName, fn.sig))
			}
			return true
		}
		if (!fn.variadic && got != fn.minArgs) || (fn.variadic && got < fn.minArgs) {
			seenCalls[callName] = true
			wantDesc := fmt.Sprintf("%d", fn.minArgs)
			if fn.variadic {
				wantDesc = fmt.Sprintf("at least %d", fn.minArgs)
			}
			notes = append(notes, fmt.Sprintf("call %s(...) has %d arg(s), want %s (%s)", callName, got, wantDesc, fn.sig))
		}
		return true
	})

	for _, note := range notes {
		base += "\ndiagnostics: " + note
	}
	return base
}

type codeQuery struct {
	Action, Path, Symbol string
	Line, Column         int
}

// Code discovers optional gopls support when building the tool registry.
func Code() agent.Tool {
	actions := []string{"outline", "symbols", "diagnostics"}
	gopls, err := exec.LookPath("gopls")
	if err == nil && filepath.IsAbs(gopls) && os.Getenv("BRUS_SHELL") != "0" {
		actions = append(actions, "definition", "references", "implementations", "callers", "callees", "hover", "check")
	} else {
		gopls = ""
	}
	schema := actionSchema("code", "Go navigation. symbols searches declarations by substring. Position queries take 1-based line and byte column. diagnostics checks syntax, check runs gopls.", actions, map[string]string{"path": "string", "symbol": "string", "line": "integer", "column": "integer"})
	return agent.Tool{Schema: schema, Replay: agent.Safe, Execute: func(ctx context.Context, root, raw string) (string, error) {
		var a codeQuery
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "", err
		}
		r, err := os.OpenRoot(root)
		if err != nil {
			return "", err
		}
		defer r.Close()
		if a.Action == "symbols" && a.Path == "" {
			paths, err := globTool().Execute(ctx, root, `{"path":"**/*.go"}`)
			if err != nil {
				return "", err
			}
			var out strings.Builder
			for _, path := range strings.Split(paths, "\n") {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				if strings.HasPrefix(path, "[truncated") {
					out.WriteString(path)
					break
				}
				if !strings.HasSuffix(path, ".go") {
					continue
				}
				a.Path = path
				result, err := goOutline(r, a)
				if err == nil {
					out.WriteString(result)
				}
				if out.Len() > 48000 {
					out.WriteString("[truncated; narrow symbol or path]")
					break
				}
			}
			return out.String(), nil
		}
		if !filepath.IsLocal(a.Path) || !strings.HasSuffix(a.Path, ".go") {
			return "", errors.New("workspace .go file required")
		}
		switch a.Action {
		case "outline", "symbols", "diagnostics":
			return goOutline(r, a)
		}
		if gopls == "" {
			return "", errors.New("gopls unavailable; use outline, symbols or grep")
		}
		op := map[string]string{"definition": "definition", "references": "references", "implementations": "implementation", "hover": "definition", "callers": "call_hierarchy", "callees": "call_hierarchy", "check": "check"}[a.Action]
		if op == "" {
			return "", errors.New("unknown code action")
		}
		st, e := r.Stat(a.Path)
		if e != nil || !st.Mode().IsRegular() {
			return "", errors.New("regular file required")
		}
		pos := "./" + filepath.ToSlash(filepath.Clean(a.Path))
		if a.Action != "check" {
			if a.Line < 1 || a.Column < 1 {
				return "", errors.New("require line and column")
			}
			pos += fmt.Sprintf(":%d:%d", a.Line, a.Column)
		}
		if op == "references" {
			// gopls v0.25 takes a target plus -pos. Older versions take the position alone.
			symbol, e := identifierAt(r, a)
			if e != nil {
				return "", e
			}
			text, e := inspectCommand(ctx, root, gopls, op, "-pos", pos, symbol)
			if e == nil || !strings.Contains(e.Error(), "flag provided but not defined") {
				return text, e
			}
		}
		text, err := inspectCommand(ctx, root, gopls, op, pos)
		if err == nil && op == "call_hierarchy" {
			var selected []string
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, strings.TrimSuffix(a.Action, "s")+"[") || strings.HasPrefix(line, "identifier:") {
					selected = append(selected, line)
				}
			}
			text = strings.Join(selected, "\n")
		}
		return text, err
	}}
}

func identifierAt(r *os.Root, q codeQuery) (string, error) {
	f, err := r.Open(q.Path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, q.Path, io.LimitReader(f, maxReadBytes+1), parser.SkipObjectResolution)
	if file == nil {
		return "", err
	}
	var name string
	ast.Inspect(file, func(node ast.Node) bool {
		if id, ok := node.(*ast.Ident); ok {
			pos := fs.PositionFor(id.Pos(), false)
			if pos.Line == q.Line && pos.Column <= q.Column && q.Column < pos.Column+len(id.Name) {
				name = id.Name
			}
		}
		return name == ""
	})
	if name == "" {
		return "", errors.New("no identifier at this position")
	}
	return name, nil
}

func goOutline(r *os.Root, a codeQuery) (string, error) {
	st, err := r.Stat(a.Path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxReadBytes {
		return "", errors.New("expected regular Go source up to 4 MiB")
	}
	f, err := r.Open(a.Path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	src, err := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
	if err != nil {
		return "", err
	}
	if a.Action == "diagnostics" {
		return "Go syntax checked" + diagnostics(a.Path, string(src)), nil
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, a.Path, src, parser.SkipObjectResolution)
	if file == nil {
		return "", err
	}
	var out strings.Builder
	add := func(n ast.Node, kind, name string) {
		if strings.Contains(strings.ToLower(name), strings.ToLower(a.Symbol)) {
			fmt.Fprintf(&out, "%s:%d-%d %s %s\n", a.Path, fs.PositionFor(n.Pos(), false).Line, fs.PositionFor(n.End(), false).Line, kind, name)
		}
	}
	goDeclarations(file, add)
	return out.String(), nil
}

func symbolRange(path string, src []byte, name string) (int, int, error) {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, path, src, parser.SkipObjectResolution)
	if file == nil {
		return 0, 0, err
	}
	first, last, count := 0, 0, 0
	goDeclarations(file, func(n ast.Node, kind, symbol string) {
		if name != symbol && !strings.HasSuffix(symbol, "."+name) {
			return
		}
		count++
		first = fs.PositionFor(n.Pos(), false).Line
		last = fs.PositionFor(n.End(), false).Line
	})
	if count != 1 {
		return 0, 0, fmt.Errorf("found %d declarations for %q; inspect code outline", count, name)
	}
	return first, last, nil
}

func goDeclarations(file *ast.File, add func(ast.Node, string, string)) {
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 && d.Recv.List[0].Type != nil {
				name = types.ExprString(d.Recv.List[0].Type) + "." + name
			}
			add(d, "func", name)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch v := spec.(type) {
				case *ast.TypeSpec:
					add(v, "type", v.Name.Name)
				case *ast.ValueSpec:
					for _, id := range v.Names {
						add(v, d.Tok.String(), id.Name)
					}
				}
			}
		}
	}

}

// Only fixed executables and options selected by the host are accepted.
func inspectCommand(ctx context.Context, root string, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("missing command")
	}
	real, _, err := resolveShellWorkdir(root, ".")
	if err != nil {
		return "", err
	}
	tmpDir, terr := os.MkdirTemp("", "brus-inspect-*")
	if terr != nil {
		return "", terr
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	realTmp := tmpDir
	if resolved, rerr := filepath.EvalSymlinks(tmpDir); rerr == nil {
		realTmp = resolved
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = real
	cmd.Env = append(safeShellEnv(realTmp, realTmp),
		"GOPROXY=off",
		"GOTOOLCHAIN=local",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CEILING_DIRECTORIES="+filepath.Dir(real),
	)
	cmd.WaitDelay = osWaitDelay
	w := &output{}
	cmd.Stdout = w
	cmd.Stderr = w
	err = runManagedCmd(ctx, cmd)
	text := redactSecrets(w.buf.String())
	if err != nil {
		return "", fmt.Errorf("inspection failed (%v): %.1024s", err, text)
	}
	if w.drop > 0 {
		text += "\n[truncated at 512 KiB; narrow path]"
	}
	return text, nil
}

// GitInspect returns either the status or diff query for a workspace checkout.
func GitInspect(diff bool) agent.Tool {
	name, desc := "git_status", "Read concise Git status including untracked files"
	props := map[string]any{"path": map[string]string{"type": "string"}}
	if diff {
		name, desc = "git_diff", "Git diff with stat. Filter by path/staged. offset and limit count lines; summary returns stats only."
		for _, k := range []string{"offset", "limit"} {
			props[k] = map[string]string{"type": "integer"}
		}
		for _, k := range []string{"staged", "summary"} {
			props[k] = map[string]string{"type": "boolean"}
		}
	}
	schema := ai.Schema{Name: name, Description: desc, Parameters: map[string]any{"type": "object", "properties": props, "additionalProperties": false}}
	return agent.Tool{Schema: schema, Replay: agent.Safe, Execute: func(ctx context.Context, root, raw string) (string, error) {
		var a struct {
			Path            string
			Staged, Summary bool
			Offset, Limit   int
		}
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return "", err
		}
		if a.Path != "" && !filepath.IsLocal(a.Path) {
			return "", errors.New("workspace-relative path required")
		}
		if _, err := os.Lstat(filepath.Join(root, ".git")); err != nil {
			return "", errors.New("workspace root is not a Git checkout")
		}
		args := []string{"git", "--literal-pathspecs", "--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}
		if diff {
			args = append(args, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--stat", "--ignore-submodules=all")
			if !a.Summary {
				args = append(args, "--patch")
			}
			if a.Staged {
				args = append(args, "--cached")
			}
		} else {
			args = append(args, "status", "--short", "--ignore-submodules=all")
		}
		args = append(args, "--")
		if a.Path != "" {
			args = append(args, a.Path)
		}
		text, e := inspectCommand(ctx, root, args...)
		if e != nil {
			return "", e
		}
		if !diff {
			return text, nil
		}
		lines := strings.Split(text, "\n")
		dirtyNotice := ""
		if a.Path == "" && !a.Summary && a.Offset == 0 {
			dirtyFiles := 0
			for _, l := range lines {
				if strings.HasPrefix(l, "diff --git ") {
					break
				}
				if strings.Contains(l, " | ") {
					dirtyFiles++
				}
			}
			if dirtyFiles > 8 {
				dirtyNotice = fmt.Sprintf("[dirty tree: %d files modified; pass path=\"<file>\" or summary:true to avoid unrelated diff noise]\n", dirtyFiles)
			}
		}
		start := min(max(a.Offset, 0), len(lines))
		if a.Limit <= 0 {
			a.Limit = 200
		}
		end := start + min(len(lines)-start, a.Limit, 500)
		text = dirtyNotice + strings.Join(lines[start:end], "\n")
		if end < len(lines) {
			text += fmt.Sprintf("\n[next offset=%d]", end)
		}
		return text, nil
	}}
}
