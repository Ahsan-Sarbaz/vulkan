package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
)

// missingNames are the exported names types.go, consts.go and commands.go in dir
// have and the new contents, all together, do not. Khronos takes extensions out
// of the registry that drivers in use still have, as it did
// VK_KHR_portability_subset in 1.4.370, so a name that goes is a decision.
func missingNames(dir string, contents ...[]byte) ([]string, error) {
	now := map[string]bool{}
	for _, src := range contents {
		names, err := exported("new.go", src)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			now[n] = true
		}
	}
	var gone []string
	for _, f := range []string{"types.go", "consts.go", "commands.go"} {
		names, err := exported(filepath.Join(dir, f), nil)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if !now[n] {
				gone = append(gone, n)
			}
		}
	}
	slices.Sort(gone)
	return gone, nil
}

// exported lists a file's exported declarations, a method as Type.Method. src is
// its contents, or nil to read it.
func exported(path string, src []byte) ([]string, error) {
	var from any
	if src != nil {
		from = src
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, from, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var names []string
	add := func(prefix string, id *ast.Ident) {
		if id.IsExported() {
			names = append(names, prefix+id.Name)
		}
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			prefix := ""
			if d.Recv != nil {
				if star, ok := d.Recv.List[0].Type.(*ast.StarExpr); ok {
					prefix = star.X.(*ast.Ident).Name + "."
				}
			}
			add(prefix, d.Name)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					add("", s.Name)
				case *ast.ValueSpec:
					for _, id := range s.Names {
						add("", id)
					}
				}
			}
		}
	}
	return names, nil
}
