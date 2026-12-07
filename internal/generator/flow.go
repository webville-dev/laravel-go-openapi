package generator

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"slices"
)

// A cause is a status that an error answers with once it reaches web.Fail,
// and why.
type cause struct {
	status int
	// reason is a sentence for the response's description. Empty is the
	// usual reason for the status, from descriptions.
	reason string
	// denial marks an *auth.Denial, which auth.Can, auth.Allows, and
	// Allowed turn into false, nil rather than returning as an error.
	denial bool
}

// causes are the statuses an error value may answer with. An error from
// Builder.First carries a 404 until the code tests for the missing row.
type causes []cause

// with returns c and the causes of more that it doesn't have yet, in that
// order. It returns a new list and never changes c, as only and without
// don't: two variables may share one causes.
func (c causes) with(more ...cause) causes {
	out := slices.Clone(c)
	for _, one := range more {
		if !slices.Contains(out, one) {
			out = append(out, one)
		}
	}

	return out
}

// without returns the causes that aren't a non-denial of status.
func (c causes) without(status int) causes {
	return slices.DeleteFunc(slices.Clone(c), func(one cause) bool { return one.status == status && !one.denial })
}

// withoutDenials returns the causes that aren't authorization denials.
func (c causes) withoutDenials() causes {
	return slices.DeleteFunc(slices.Clone(c), func(one cause) bool { return one.denial })
}

// only returns the non-denial causes of status.
func (c causes) only(status int) causes {
	return slices.DeleteFunc(slices.Clone(c), func(one cause) bool { return one.status != status || one.denial })
}

// state is what each error variable may hold where the walk has got to.
type state map[types.Object]causes

// clone returns a copy of s for one branch to change apart from the
// other. The causes themselves are shared, which is safe because nothing
// changes a causes in place.
func (s state) clone() state {
	out := make(state, len(s))
	maps.Copy(out, s)

	return out
}

// join returns what the variables may hold after either of two paths.
func join(a, b state) state {
	out := a.clone()
	for obj, c := range b {
		out[obj] = out[obj].with(c...)
	}

	return out
}

// stmts walks the statements that can run, in order, and reports whether
// they always return. Statements after a return are never read, so a
// helper that returns early documents only the responses it can reach.
func (b *builder) stmts(f *frame, list []ast.Stmt) (returns bool) {
	for _, s := range list {
		if b.stmt(f, s) {
			return true
		}
	}

	return false
}

// stmt walks one statement and reports whether it always returns. Only a
// return ends a block: break, continue, goto, and panic don't, so the walk
// may read more than runs and never less.
func (b *builder) stmt(f *frame, s ast.Stmt) (returns bool) {
	switch s := s.(type) {
	case nil:
		return false

	case *ast.ReturnStmt:
		b.exprs(f, s.Results...)
		f.returned(s)

		return true

	case *ast.BlockStmt:
		return b.stmts(f, s.List)

	case *ast.LabeledStmt:
		return b.stmt(f, s.Stmt)

	case *ast.IfStmt:
		return b.ifStmt(f, s)

	case *ast.SwitchStmt:
		return b.switchStmt(f, s)

	case *ast.TypeSwitchStmt:
		b.stmt(f, s.Init)
		b.stmt(f, s.Assign)
		b.clauses(f, s.Body, false)

	case *ast.SelectStmt:
		b.clauses(f, s.Body, false)

	case *ast.ForStmt:
		b.stmt(f, s.Init)
		b.exprs(f, s.Cond)
		before := f.errs.clone()
		b.stmts(f, s.Body.List)
		b.stmt(f, s.Post)
		f.errs = join(before, f.errs)

	case *ast.RangeStmt:
		b.exprs(f, s.X)
		before := f.errs.clone()
		b.stmts(f, s.Body.List)
		f.errs = join(before, f.errs)

	case *ast.AssignStmt:
		b.exprs(f, s.Rhs...)
		b.exprs(f, s.Lhs...)
		f.assign(s.Lhs, s.Rhs)

	case *ast.DeclStmt:
		decl, ok := s.Decl.(*ast.GenDecl)
		if !ok {
			return false
		}
		for _, one := range decl.Specs {
			if value, ok := one.(*ast.ValueSpec); ok {
				b.exprs(f, value.Values...)
				names := make([]ast.Expr, len(value.Names))
				for i, name := range value.Names {
					names[i] = name
				}
				f.assign(names, value.Values)
			}
		}

	case *ast.ExprStmt:
		b.exprs(f, s.X)
	case *ast.GoStmt:
		b.exprs(f, s.Call)
	case *ast.DeferStmt:
		b.exprs(f, s.Call)
	case *ast.SendStmt:
		b.exprs(f, s.Chan, s.Value)
	case *ast.IncDecStmt:
		b.exprs(f, s.X)
	}

	return false
}

// ifStmt walks the branch that runs when the condition is a constant here,
// as it is when a helper is called with true, and both branches otherwise.
func (b *builder) ifStmt(f *frame, s *ast.IfStmt) (returns bool) {
	b.stmt(f, s.Init)

	whenTrue, whenFalse := f.refine(s.Cond)
	b.exprs(f, s.Cond)

	if value, known := f.truth(s.Cond); known {
		if value {
			return b.stmts(f, s.Body.List)
		}

		return b.stmt(f, s.Else)
	}

	before := f.errs
	f.errs = before.clone().apply(whenTrue)
	thenReturns := b.stmts(f, s.Body.List)
	after := f.errs

	f.errs = before.clone().apply(whenFalse)
	elseReturns := b.stmt(f, s.Else)

	switch {
	case thenReturns && elseReturns:
		return true
	case thenReturns:
		// Only the other path goes on.
	case elseReturns:
		f.errs = after
	default:
		f.errs = join(after, f.errs)
	}

	return false
}

// switchStmt walks the clause that runs when the tag and the cases are
// constants here, and every clause otherwise.
func (b *builder) switchStmt(f *frame, s *ast.SwitchStmt) (returns bool) {
	b.stmt(f, s.Init)
	b.exprs(f, s.Tag)

	if clause, known := f.chosen(s); known {
		if clause == nil {
			return false
		}

		return b.stmts(f, clause.Body)
	}

	b.clauses(f, s.Body, s.Tag == nil)

	return false
}

// chosen returns the clause of a switch that runs, when the tag and every
// case before it are constants here. It returns nil when no clause runs.
func (f *frame) chosen(s *ast.SwitchStmt) (clause *ast.CaseClause, known bool) {
	tag := constant.MakeBool(true)
	if s.Tag != nil {
		if tag = f.constant(s.Tag); tag == nil {
			return nil, false
		}
	}

	var fallback *ast.CaseClause
	for _, one := range s.Body.List {
		clause := one.(*ast.CaseClause)
		if hasFallthrough(clause) {
			return nil, false
		}
		if clause.List == nil {
			fallback = clause
			continue
		}
		for _, expr := range clause.List {
			value := f.constant(expr)
			if value == nil || !comparableConstants(tag, value) {
				return nil, false
			}
			if constant.Compare(tag, token.EQL, value) {
				return clause, true
			}
		}
	}

	return fallback, true
}

// hasFallthrough reports whether a clause ends in fallthrough, which runs
// the next clause whatever its case says. chosen gives up on a switch
// that has one, and every clause is walked.
func hasFallthrough(clause *ast.CaseClause) bool {
	if len(clause.Body) == 0 {
		return false
	}
	branch, ok := clause.Body[len(clause.Body)-1].(*ast.BranchStmt)

	return ok && branch.Tok == token.FALLTHROUGH
}

// clauses walks every clause of a switch or select. The cases of a switch
// without a tag are conditions tested in turn, as an if and its else ifs
// are.
func (b *builder) clauses(f *frame, body *ast.BlockStmt, conditions bool) {
	before := f.errs
	var after state
	exhaustive := false
	for _, one := range body.List {
		var list []ast.Expr
		var stmts []ast.Stmt
		switch clause := one.(type) {
		case *ast.CaseClause:
			list, stmts = clause.List, clause.Body
			exhaustive = exhaustive || clause.List == nil
		case *ast.CommClause:
			stmts = clause.Body
			exhaustive = exhaustive || clause.Comm == nil
			if clause.Comm != nil {
				stmts = append([]ast.Stmt{clause.Comm}, stmts...)
			}
		}

		f.errs = before.clone()
		if conditions && len(list) == 1 {
			whenTrue, whenFalse := f.refine(list[0])
			b.exprs(f, list[0])
			before = f.errs.clone().apply(whenFalse)
			f.errs = f.errs.apply(whenTrue)
		} else {
			b.exprs(f, list...)
		}

		if !b.stmts(f, stmts) {
			if after == nil {
				after = f.errs
			} else {
				after = join(after, f.errs)
			}
		}
	}

	switch {
	case after == nil:
		f.errs = before
	case exhaustive:
		f.errs = after
	default:
		f.errs = join(before, after)
	}
}

// exprs documents the calls in expressions, innermost first, as they run.
// A function literal's statements are walked where the literal is written,
// and its returns end only the literal.
func (b *builder) exprs(f *frame, list ...ast.Expr) {
	for _, expr := range list {
		if expr == nil {
			continue
		}
		ast.Inspect(expr, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.FuncLit:
				b.literal(f, node)

				return false
			case *ast.CallExpr:
				b.exprs(f, node.Fun)
				b.exprs(f, node.Args...)
				f.results[node] = b.call(f, node)

				return false
			case *ast.CompositeLit:
				b.composite(f, node)
			}

			return true
		})
	}
}

// literal walks a function literal. What it returns is kept for the call
// it is passed to: db.Transaction returns the error its callback does.
func (b *builder) literal(f *frame, lit *ast.FuncLit) {
	outer, outerReturns, before := f.fn, f.returns, f.errs.clone()
	f.fn, f.returns = lit.Type, nil

	b.stmts(f, lit.Body.List)

	f.lits[lit] = f.returns
	f.fn, f.returns = outer, outerReturns
	// The literal may run later, more than once, or never.
	f.errs = join(before, f.errs)
}

// assign records what the error variables on the left now hold.
func (f *frame) assign(lhs, rhs []ast.Expr) {
	var results []causes
	if len(rhs) == 1 && len(lhs) > 1 {
		if call, ok := ast.Unparen(rhs[0]).(*ast.CallExpr); ok {
			results = f.results[call]
		}
	}

	for i, target := range lhs {
		id, ok := ast.Unparen(target).(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		obj := f.info().ObjectOf(id)
		if obj == nil || !isError(obj.Type()) {
			continue
		}

		var held causes
		switch {
		case len(lhs) == len(rhs):
			held = f.causesOf(rhs[i])
		case i < len(results):
			held = results[i]
		}
		if len(held) == 0 {
			delete(f.errs, obj)
		} else {
			f.errs[obj] = held
		}
	}
}

// returned records what a return statement gives each result.
func (f *frame) returned(s *ast.ReturnStmt) {
	if f.fn == nil || f.fn.Results == nil {
		return
	}

	var held []causes
	switch {
	case len(s.Results) == 0:
		// Named results are returned as they are.
		for _, field := range f.fn.Results.List {
			for _, name := range field.Names {
				held = append(held, f.errs[f.info().ObjectOf(name)])
			}
		}
	case len(s.Results) == 1 && f.fn.Results.NumFields() > 1:
		if call, ok := ast.Unparen(s.Results[0]).(*ast.CallExpr); ok {
			held = f.results[call]
		}
	default:
		for _, result := range s.Results {
			held = append(held, f.causesOf(result))
		}
	}

	for i, one := range held {
		for len(f.returns) <= i {
			f.returns = append(f.returns, nil)
		}
		f.returns[i] = f.returns[i].with(one...)
	}
}

// causesOf returns what the error that expr holds may answer with.
func (f *frame) causesOf(expr ast.Expr) causes {
	switch e := ast.Unparen(expr).(type) {
	case *ast.Ident:
		obj := f.info().ObjectOf(e)
		if held, ok := f.errs[obj]; ok {
			return held
		}
		// A helper that is handed an error answers with what its caller's
		// error would.
		if v, ok := obj.(*types.Var); ok && !f.mutated[v] {
			if arg, bound := f.args[v]; bound && arg.in != nil {
				return arg.in.causesOf(arg.expr)
			}
		}
		// A local that holds a policy or a concrete denial isn't tracked
		// in errs, which holds error variables only.
		if obj != nil && !isError(obj.Type()) {
			if value, ok := f.assigned[obj]; ok {
				return f.causesOf(value)
			}
		}
	case *ast.CallExpr:
		if results := f.results[e]; len(results) > 0 {
			return results[len(results)-1]
		}
		if f.info().Types[e.Fun].IsType() && len(e.Args) == 1 {
			return f.causesOf(e.Args[0])
		}
	case *ast.FuncLit:
		// A function that is handed on answers with what it returns once
		// it is called, as a policy does inside auth.Authorize.
		if results := f.lits[e]; len(results) > 0 {
			return results[len(results)-1]
		}
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			if status, ok := f.denialStatus(e.X); ok {
				return causes{{status: status, denial: true}}
			}
		}
	}

	return nil
}

// denialStatus returns the constant HTTP status of an auth.Denial literal.
func (f *frame) denialStatus(expr ast.Expr) (int, bool) {
	lit, ok := ast.Unparen(expr).(*ast.CompositeLit)
	if !ok || !isNamed(f.info().TypeOf(lit), authPkg, "Denial") {
		return 0, false
	}
	for i, element := range lit.Elts {
		switch element := element.(type) {
		case *ast.KeyValueExpr:
			if name, ok := element.Key.(*ast.Ident); ok && name.Name == "Status" {
				status, known := f.constInt(element.Value)

				return int(status), known && status > 0
			}
		default:
			if i == 0 {
				status, known := f.constInt(element)

				return int(status), known && status > 0
			}
		}
	}

	return 0, false
}

var errorInterface = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

// isError reports whether t is the error interface itself. A concrete
// type that implements error isn't: only values declared as error are
// tracked. It is false for a nil t, the type of an expression that has
// none.
func isError(t types.Type) bool {
	return t != nil && types.Identical(t, types.Universe.Lookup("error").Type())
}

// implementsError reports whether t is error or a concrete type that
// implements it, such as *auth.Denial.
func implementsError(t types.Type) bool {
	return t != nil && types.Implements(t, errorInterface)
}

// A fact is what a condition says of an error variable: that it is, or
// isn't, the error of a missing row.
type fact struct {
	// obj is the error variable.
	obj types.Object
	// missing is true when the condition proves the error is that of a
	// missing row, and false when it proves it isn't.
	missing bool
}

// apply narrows s by what a condition proved, in place, and returns it. A
// variable that is the error of a missing row answers 404 and nothing
// else; one that isn't no longer answers 404. A variable left with nothing
// to answer is dropped, and a fact about a variable that s doesn't hold is
// ignored. Callers that still need s as it was pass a clone.
func (s state) apply(facts []fact) state {
	for _, one := range facts {
		held, ok := s[one.obj]
		if !ok {
			continue
		}
		if one.missing {
			held = held.only(notFound)
		} else {
			held = held.without(notFound)
		}
		if len(held) == 0 {
			delete(s, one.obj)
		} else {
			s[one.obj] = held
		}
	}

	return s
}

// refine returns what a condition says of the error variables when it is
// true and when it is false. After
//
//	if db.IsNotFound(err) { return web.JSON(nil) }
//
// the error is no longer one that answers 404. The tests it reads are
// marked, so that visiting them doesn't drop the 404 on every path.
func (f *frame) refine(cond ast.Expr) (whenTrue, whenFalse []fact) {
	switch e := ast.Unparen(cond).(type) {
	case *ast.CallExpr:
		if obj := f.missingTest(e); obj != nil {
			f.refined[e] = true

			return []fact{{obj, true}}, []fact{{obj, false}}
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			whenTrue, whenFalse = f.refine(e.X)

			return whenFalse, whenTrue
		}
	case *ast.BinaryExpr:
		leftTrue, leftFalse := f.refine(e.X)
		rightTrue, rightFalse := f.refine(e.Y)
		switch e.Op {
		case token.LAND:
			return append(leftTrue, rightTrue...), nil
		case token.LOR:
			return nil, append(leftFalse, rightFalse...)
		}
	}

	return nil, nil
}

// truth evaluates a condition. known is false when the condition depends
// on the request.
func (f *frame) truth(cond ast.Expr) (value, known bool) {
	folded := f.constant(cond)
	if folded == nil || folded.Kind() != constant.Bool {
		return false, false
	}

	return constant.BoolVal(folded), true
}

// constant returns the value of expr when it is a constant where the walk
// is: a Go constant, a parameter that the caller passed a constant for and
// the function never changes, a local that is assigned a constant once, or
// an operation on those. It returns nil for anything else.
func (f *frame) constant(expr ast.Expr) constant.Value {
	if f == nil || expr == nil {
		return nil
	}
	expr = ast.Unparen(expr)
	if value := f.info().Types[expr].Value; value != nil {
		return value
	}

	switch e := expr.(type) {
	case *ast.Ident:
		obj := f.info().ObjectOf(e)
		if obj == nil || f.mutated[obj] {
			return nil
		}
		if v, ok := obj.(*types.Var); ok {
			if arg, bound := f.args[v]; bound {
				return arg.in.constant(arg.expr)
			}
		}
		if value, ok := f.assigned[obj]; ok {
			return f.constant(value)
		}

	case *ast.UnaryExpr:
		if x := f.constant(e.X); x != nil && e.Op == token.NOT && x.Kind() == constant.Bool {
			return constant.MakeBool(!constant.BoolVal(x))
		}

	case *ast.BinaryExpr:
		x, y := f.constant(e.X), f.constant(e.Y)
		switch e.Op {
		case token.LAND, token.LOR:
			// One side settles it when it is false for && or true for ||.
			settles := e.Op == token.LOR
			for _, side := range []constant.Value{x, y} {
				if side != nil && side.Kind() == constant.Bool && constant.BoolVal(side) == settles {
					return constant.MakeBool(settles)
				}
			}
			if x != nil && y != nil && x.Kind() == constant.Bool && y.Kind() == constant.Bool {
				return constant.MakeBool(!settles)
			}
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			if x != nil && y != nil && comparableConstants(x, y) && (x.Kind() != constant.Bool || e.Op == token.EQL || e.Op == token.NEQ) {
				return constant.MakeBool(constant.Compare(x, e.Op, y))
			}
		}
	}

	return nil
}

// comparableConstants reports whether constant.Compare can compare two
// constants.
func comparableConstants(x, y constant.Value) bool {
	numeric := func(v constant.Value) bool { return v.Kind() == constant.Int || v.Kind() == constant.Float }

	return x.Kind() == y.Kind() && x.Kind() != constant.Unknown || numeric(x) && numeric(y)
}
