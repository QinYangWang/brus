package uisite

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
)

type FieldDoc struct {
	Name   string
	Type   string
	Values []string
	Doc    string
}

type StructDoc struct {
	Name       string
	PkgPath    string
	SourcePath string
	Line       int
	Fields     []FieldDoc
}

type apiIndex struct {
	enums   map[string][]string
	structs map[string][]StructDoc
}

func extractAPI(root string, names []string) (map[string][]StructDoc, error) {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	idx := &apiIndex{enums: map[string][]string{}, structs: map[string][]StructDoc{}}
	compsDir := filepath.Join(root, "components")
	fset := token.NewFileSet()
	err := filepath.WalkDir(compsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		relDir, _ := filepath.Rel(root, filepath.Dir(path))
		relFile, _ := filepath.Rel(root, path)
		pkgLabel := filepath.ToSlash(relDir)
		collectConsts(f, pkgLabel, idx.enums)
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || !want[ts.Name.Name] {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				sd := StructDoc{
					Name: ts.Name.Name, PkgPath: pkgLabel,
					SourcePath: filepath.ToSlash(relFile), Line: fset.Position(ts.Pos()).Line,
				}
				for _, field := range st.Fields.List {
					if len(field.Names) == 0 {
						continue
					}
					var buf bytes.Buffer
					_ = format.Node(&buf, fset, field.Type)
					typ := buf.String()
					typName := baseTypeName(field.Type)
					vals := idx.enums[pkgLabel+"."+typName]
					if len(vals) > 14 {
						vals = append(slicesClone(vals[:12]), "…")
					}
					doc := strings.TrimSpace(strings.TrimSuffix(strings.Join([]string{field.Doc.Text(), field.Comment.Text()}, " "), "\n"))
					doc = strings.Join(strings.Fields(doc), " ")
					for _, n := range field.Names {
						sd.Fields = append(sd.Fields, FieldDoc{
							Name: n.Name, Type: typ, Values: slicesClone(vals), Doc: doc,
						})
					}
				}
				idx.structs[ts.Name.Name] = append(idx.structs[ts.Name.Name], sd)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := map[string][]StructDoc{}
	for k, list := range idx.structs {
		sort.Slice(list, func(i, j int) bool { return list[i].PkgPath < list[j].PkgPath })
		out[k] = list
	}
	return out, nil
}

func slicesClone[T any](in []T) []T {
	if in == nil {
		return nil
	}
	return append([]T(nil), in...)
}

func baseTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return baseTypeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	}
	return ""
}

func collectConsts(f *ast.File, pkg string, out map[string][]string) {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		lastType := ""
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typName := ""
			if vs.Type != nil {
				typName = baseTypeName(vs.Type)
				lastType = typName
			} else if len(vs.Values) == 0 {
				typName = lastType
			}
			if typName == "" {
				continue
			}
			for _, n := range vs.Names {
				if n.IsExported() {
					key := pkg + "." + typName
					out[key] = append(out[key], n.Name)
				}
			}
		}
	}
}

func githubSourceURL(repo, path string, line int) string {
	return fmt.Sprintf("https://github.com/%s/blob/main/%s#L%d", repo, path, line)
}
