// Command check type-checks the generated binding in a directory, for an
// architecture, and writes what it declares as JSON, for check.py to hold to the
// registry.
package main

import (
	"encoding/json"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
)

type field struct {
	Name, Type string
	Off, Size  int64
	Comment    string `json:",omitempty"`
}
type typ struct {
	Kind        string // struct union basic alias
	Under       string
	Alias       string
	Size, Align int64
	Fields      []field
	Methods     map[string]string
}
type cnst struct{ Type, Val string }
type fn struct {
	Params []field
	Ret    string
	Body   string
	Doc    string
}

func main() {
	dir := os.Args[1]
	fset := token.NewFileSet()
	var files []*ast.File
	src := map[string][]byte{}
	for _, n := range []string{"types.go", "consts.go", "commands.go", "procs.go", "generated.go", "loader.go", "load.go"} {
		p := filepath.Join(dir, n)
		b, _ := os.ReadFile(p)
		src[p] = b
		f, err := parser.ParseFile(fset, p, b, parser.ParseComments)
		if err != nil {
			panic(err)
		}
		files = append(files, f)
	}
	sizes := types.SizesFor("gc", os.Args[2])
	conf := types.Config{Importer: importer.Default(), Error: func(error) {}, IgnoreFuncBodies: true, Sizes: sizes}
	pkg, _ := conf.Check("vulkan", fset, files, nil)
	q := func(p *types.Package) string {
		if p == pkg {
			return ""
		}
		return p.Name()
	}
	T, C, F := map[string]typ{}, map[string]cnst{}, map[string]fn{}
	for _, n := range pkg.Scope().Names() {
		switch o := pkg.Scope().Lookup(n).(type) {
		case *types.TypeName:
			if o.IsAlias() {
				T[n] = typ{Kind: "alias", Alias: types.TypeString(types.Unalias(o.Type()), q)}
				continue
			}
			t := typ{Under: types.TypeString(o.Type().Underlying(), q), Size: sizes.Sizeof(o.Type()), Align: sizes.Alignof(o.Type()), Methods: map[string]string{}}
			t.Kind = "basic"
			if s, ok := o.Type().Underlying().(*types.Struct); ok {
				t.Kind, t.Under = "struct", ""
				var vs []*types.Var
				for i := range s.NumFields() {
					vs = append(vs, s.Field(i))
				}
				offs := sizes.Offsetsof(vs)
				for i, v := range vs {
					t.Fields = append(t.Fields, field{Name: v.Name(), Type: types.TypeString(v.Type(), q), Off: offs[i], Size: sizes.Sizeof(v.Type())})
				}
			}
			ms := types.NewMethodSet(types.NewPointer(o.Type()))
			for i := range ms.Len() {
				f := ms.At(i).Obj()
				t.Methods[f.Name()] = strings.TrimPrefix(types.TypeString(f.Type(), q), "func")
			}
			T[n] = t
		case *types.Const:
			v := o.Val()
			s := v.ExactString()
			if v.Kind() == constant.String {
				s = constant.StringVal(v)
			}
			C[n] = cnst{types.TypeString(o.Type(), q), s}
		}
	}
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil {
				continue
			}
			obj := pkg.Scope().Lookup(fd.Name.Name)
			if obj == nil {
				continue
			}
			sg := obj.Type().(*types.Signature)
			var g fn
			for i := range sg.Params().Len() {
				p := sg.Params().At(i)
				g.Params = append(g.Params, field{Name: p.Name(), Type: types.TypeString(p.Type(), q), Size: sizes.Sizeof(p.Type())})
			}
			if sg.Results().Len() > 0 {
				g.Ret = types.TypeString(sg.Results().At(0).Type(), q)
			}
			b := src[fset.File(fd.Pos()).Name()]
			g.Body = string(b[fset.Position(fd.Body.Pos()).Offset:fset.Position(fd.Body.End()).Offset])
			g.Doc = fd.Doc.Text()
			if fd.Doc == nil {
				F[fd.Name.Name] = g
				continue
			}
			for _, c := range fd.Doc.List {
				if strings.HasPrefix(c.Text, "//go:") {
					g.Doc += c.Text + "\n"
				}
			}
			F[fd.Name.Name] = g
		}
	}
	json.NewEncoder(os.Stdout).Encode(map[string]any{"types": T, "consts": C, "funcs": F})
}
