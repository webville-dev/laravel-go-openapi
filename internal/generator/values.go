package generator

import (
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/packages"
)

// varDecl is a package-level variable's initial value.
type varDecl struct {
	value ast.Expr
	pkg   *packages.Package
}

// indexVars records the package-level variables of file that have an
// initial value, and the ones that anything in the file changes: a list
// that is appended to somewhere isn't the list its declaration shows.
func (g *generator) indexVars(pkg *packages.Package, file *ast.File) {
	info := pkg.TypesInfo
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, one := range gen.Specs {
			value, ok := one.(*ast.ValueSpec)
			if !ok || len(value.Names) != len(value.Values) {
				continue
			}
			for i, name := range value.Names {
				if v, ok := info.Defs[name].(*types.Var); ok {
					g.vars[v] = varDecl{value.Values[i], pkg}
				}
			}
		}
	}

	changed := func(expr ast.Expr) {
		if v := packageVar(info, expr); v != nil {
			g.changed[v] = true
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			for _, target := range node.Lhs {
				changed(target)
			}
		case *ast.IncDecStmt:
			changed(node.X)
		case *ast.RangeStmt:
			if node.Tok == token.ASSIGN {
				changed(node.Key)
				changed(node.Value)
			}
		case *ast.UnaryExpr:
			if node.Op == token.AND {
				changed(node.X)
			}
		case *ast.CallExpr:
			// copy and clear write to their first argument.
			if id, ok := node.Fun.(*ast.Ident); ok && len(node.Args) > 0 && (id.Name == "copy" || id.Name == "clear") {
				if _, builtin := info.Uses[id].(*types.Builtin); builtin {
					changed(node.Args[0])
				}
			}
		}

		return true
	})
}

// packageVar returns the package-level variable that expr names, or holds
// an element or a slice of.
func packageVar(info *types.Info, expr ast.Expr) *types.Var {
	for expr != nil {
		switch e := ast.Unparen(expr).(type) {
		case *ast.IndexExpr:
			expr = e.X
			continue
		case *ast.SliceExpr:
			expr = e.X
			continue
		case *ast.Ident, *ast.SelectorExpr:
			v, ok := info.ObjectOf(identOf(e)).(*types.Var)
			if ok && !v.IsField() && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
				return v
			}
		}

		return nil
	}

	return nil
}

// constList returns the values of a list that is the same for every
// request: a literal of constants, a package-level variable that nothing
// changes, a local that is assigned such a list once, or an append or
// slices.Concat of those. ok is false for a list that is built when the
// request arrives.
func (g *generator) constList(info *types.Info, expr ast.Expr, locals map[types.Object]ast.Expr, depth int) (values []any, ok bool) {
	if depth > 8 || expr == nil {
		return nil, false
	}

	switch e := ast.Unparen(expr).(type) {
	case *ast.CompositeLit:
		if !isList(info.TypeOf(e)) {
			return nil, false
		}
		values = []any{}
		for _, element := range e.Elts {
			value, ok := constValue(info.Types[element].Value)
			if !ok {
				return nil, false
			}
			values = append(values, value)
		}

		return values, true

	case *ast.Ident, *ast.SelectorExpr:
		obj := info.ObjectOf(identOf(e))
		if value, ok := locals[obj]; ok {
			return g.constList(info, value, locals, depth+1)
		}
		if v, ok := obj.(*types.Var); ok && !g.changed[v] {
			if decl, ok := g.vars[v]; ok {
				return g.constList(decl.pkg.TypesInfo, decl.value, nil, depth+1)
			}
		}

	case *ast.CallExpr:
		concat := false
		if fn := callee(info, e); fn != nil {
			concat = funcKey(fn) == "slices.Concat"
		} else if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "append" {
			_, concat = info.Uses[id].(*types.Builtin)
		}
		if !concat {
			return nil, false
		}

		_, isAppend := e.Fun.(*ast.Ident)
		values = []any{}
		for i, arg := range e.Args {
			// append's first argument is a list, and the rest are values
			// unless the last is spread. Concat's are all lists.
			if isAppend && i > 0 && (!e.Ellipsis.IsValid() || i < len(e.Args)-1) {
				value, ok := constValue(info.Types[arg].Value)
				if !ok {
					return nil, false
				}
				values = append(values, value)

				continue
			}
			inner, ok := g.constList(info, arg, locals, depth+1)
			if !ok {
				return nil, false
			}
			values = append(values, inner...)
		}

		return values, true
	}

	return nil, false
}

// isList reports whether t is a slice or an array. A nil t, the type of an
// expression that info has no record of, is neither.
func isList(t types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Underlying().(type) {
	case *types.Slice, *types.Array:
		return true
	}

	return false
}

// onceAssigned returns the local variables of a function that are given a
// value once, where they are declared, and never changed: not assigned
// again, appended to, indexed into, or pointed at.
func onceAssigned(info *types.Info, body *ast.BlockStmt) map[types.Object]ast.Expr {
	values := map[types.Object]ast.Expr{}
	spoiled := map[types.Object]bool{}
	target := func(expr ast.Expr, value ast.Expr, declares bool) {
		for expr != nil {
			switch e := ast.Unparen(expr).(type) {
			case *ast.IndexExpr:
				expr, declares = e.X, false
				continue
			case *ast.SliceExpr:
				expr, declares = e.X, false
				continue
			case *ast.Ident:
				obj := info.ObjectOf(e)
				if obj == nil {
					return
				}
				if _, seen := values[obj]; seen || !declares || info.Defs[e] == nil || value == nil {
					spoiled[obj] = true
				}
				values[obj] = value
			}

			return
		}
	}

	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			for i, name := range node.Lhs {
				var value ast.Expr
				if len(node.Lhs) == len(node.Rhs) {
					value = node.Rhs[i]
				}
				target(name, value, node.Tok == token.DEFINE)
			}
		case *ast.ValueSpec:
			for i, name := range node.Names {
				var value ast.Expr
				if len(node.Names) == len(node.Values) {
					value = node.Values[i]
				}
				target(name, value, true)
			}
		case *ast.IncDecStmt:
			target(node.X, nil, false)
		case *ast.RangeStmt:
			target(node.Key, nil, false)
			target(node.Value, nil, false)
		case *ast.UnaryExpr:
			if node.Op == token.AND {
				target(node.X, nil, false)
			}
		}

		return true
	})
	for obj := range spoiled {
		delete(values, obj)
	}

	return values
}
