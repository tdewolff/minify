package js

import (
	"bytes"
	"slices"
	"sort"

	"github.com/tdewolff/parse/v2/js"
)

const identStartLen = 54
const identContinueLen = 64

type renamer struct {
	identStart    []byte
	identContinue []byte
	identOrder    map[byte]int
	reserved      map[string]struct{}
	rename        bool
}

func newRenamer(rename, useCharFreq bool) *renamer {
	reserved := make(map[string]struct{}, len(js.Keywords))
	for name := range js.Keywords {
		reserved[name] = struct{}{}
	}
	identStart := []byte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_$")
	identContinue := []byte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_$0123456789")
	if useCharFreq {
		// sorted based on character frequency of a collection of JS samples
		identStart = []byte("etnsoiarclduhmfpgvbjy_wOxCEkASMFTzDNLRPHIBV$WUKqYGXQZJ")
		identContinue = []byte("etnsoiarcldu14023hm8f6pg57v9bjy_wOxCEkASMFTzDNLRPHIBV$WUKqYGXQZJ")
	}
	if len(identStart) != identStartLen || len(identContinue) != identContinueLen {
		panic("bad identStart or identContinue lengths")
	}
	identOrder := map[byte]int{}
	for i, c := range identStart {
		identOrder[c] = i
	}
	return &renamer{
		identStart:    identStart,
		identContinue: identContinue,
		identOrder:    identOrder,
		reserved:      reserved,
		rename:        rename,
	}
}

func (r *renamer) renameScope(scope *js.Scope) {
	if !r.rename {
		return
	}

	i := 0
	// keep function argument declaration order to improve GZIP compression
	sort.Sort(js.VarsByUses(scope.Declared[scope.NumFuncArgs:]))
	for _, v := range scope.Declared {
		v.Data = r.getName(v.Data, i)
		i++
		for r.isReserved(v.Data, scope) {
			v.Data = r.getName(v.Data, i)
			i++
		}
	}
}

// rename all private elements in a class
func (r *renamer) renameClassScope(scope *js.Scope) {
	if !r.rename {
		return
	}

	i := 0
	sort.Sort(js.VarsByUses(scope.Declared))
	for _, v := range scope.Declared {
		v.Data = append(v.Data[:1], r.getName(v.Data[1:], i)...) // keep #
		i++
	}
}

func (r *renamer) isReserved(name []byte, scope *js.Scope) bool {
	if 1 < len(name) { // there are no keywords or known globals that are one character long
		if _, ok := r.reserved[string(name)]; ok {
			return true
		}
	}
	//if scope.VarIndices != nil {
	//	for _, index := range scope.VarIndices[string(name)] {
	//		v := scope.Undeclared[index]
	//		for v.Link != nil {
	//			v = v.Link
	//		}
	//		if !bytes.Equal(v.Data, name) {
	//			panic("oops")
	//		}
	//		return true
	//	}
	//} else {
	for _, v := range scope.Undeclared {
		for v.Link != nil {
			v = v.Link
		}
		if bytes.Equal(v.Data, name) {
			return true
		}
	}
	//}
	return false
}

func (r *renamer) getIndex(name []byte) int {
	index := 0
NameLoop:
	for i := len(name) - 1; 0 <= i; i-- {
		chars := r.identContinue
		if i == 0 {
			chars = r.identStart
			index *= identStartLen
		} else {
			index *= identContinueLen
		}
		for j, c := range chars {
			if name[i] == c {
				index += j
				continue NameLoop
			}
		}
		return -1
	}
	for n := 0; n < len(name)-1; n++ {
		offset := identStartLen
		for i := 0; i < n; i++ {
			offset *= identContinueLen
		}
		index += offset
	}
	return index
}

func (r *renamer) getName(name []byte, index int) []byte {
	// Generate new names for variables where the last character is (a-zA-Z$_) and others are (a-zA-Z).
	// Thus we can have 54 one-character names and 52*54=2808 two-character names for every branch leaf.
	// That is sufficient for virtually all input.

	// one character
	if index < identStartLen {
		name[0] = r.identStart[index]
		return name[:1]
	}
	index -= identStartLen

	// two characters or more
	n := 2
	for {
		offset := identStartLen
		for i := 0; i < n-1; i++ {
			offset *= identContinueLen
		}
		if index < offset {
			break
		}
		index -= offset
		n++
	}

	if cap(name) < n {
		name = make([]byte, n)
	} else {
		name = name[:n]
	}
	name[0] = r.identStart[index%identStartLen]
	index /= identStartLen
	for i := 1; i < n; i++ {
		name[i] = r.identContinue[index%identContinueLen]
		index /= identContinueLen
	}
	return name
}

////////////////////////////////////////////////////////////////

func hasDefines(v *js.VarDecl) bool {
	for _, item := range v.List {
		if item.Default != nil {
			return true
		}
	}
	return false
}

func bindingUsed(ibinding js.IBinding) bool {
	switch binding := ibinding.(type) {
	case *js.Var:
		if 1 < binding.Uses {
			return true
		}
	case *js.BindingArray:
		for _, item := range binding.List {
			if item.Binding != nil && bindingUsed(item.Binding) {
				return true
			}
		}
		if binding.Rest != nil && bindingUsed(binding.Rest) {
			return true
		}
	case *js.BindingObject:
		for _, item := range binding.List {
			if item.Value.Binding != nil && bindingUsed(item.Value.Binding) {
				return true
			}
		}
		if binding.Rest != nil && bindingUsed(binding.Rest) {
			return true
		}
	}
	return false
}

func appendBindingVars(vs []*js.Var, ibinding js.IBinding) []*js.Var {
	switch binding := ibinding.(type) {
	case *js.Var:
		vs = append(vs, binding)
	case *js.BindingArray:
		for _, item := range binding.List {
			if item.Binding != nil {
				vs = appendBindingVars(vs, item.Binding)
			}
		}
		if binding.Rest != nil {
			vs = appendBindingVars(vs, binding.Rest)
		}
	case *js.BindingObject:
		for _, item := range binding.List {
			if item.Value.Binding != nil {
				vs = appendBindingVars(vs, item.Value.Binding)
			}
		}
		if binding.Rest != nil {
			vs = append(vs, binding.Rest)
		}
	}
	return vs
}

func appendExprVars(vs []*js.Var, iexpr js.IExpr) []*js.Var {
	switch expr := iexpr.(type) {
	case *js.Var:
		// uses inside parentheses are parsed as new variables that link to the declared one
		for expr.Link != nil {
			expr = expr.Link
		}
		vs = append(vs, expr)
	case *js.ArrayExpr:
		for _, item := range expr.List {
			vs = appendExprVars(vs, item.Value)
		}
	case *js.ObjectExpr:
		for _, item := range expr.List {
			if item.Name != nil && item.Name.Computed != nil {
				vs = appendExprVars(vs, item.Name.Computed)
			}
			vs = appendExprVars(vs, item.Value)
			if item.Init != nil {
				vs = appendExprVars(vs, item.Init)
			}
		}
	case *js.TemplateExpr:
		vs = appendExprVars(vs, expr.Tag)
		for _, item := range expr.List {
			vs = appendExprVars(vs, item.Expr)
		}
	case *js.GroupExpr:
		vs = appendExprVars(vs, expr.X)
	case *js.IndexExpr:
		vs = appendExprVars(vs, expr.X)
		vs = appendExprVars(vs, expr.Y)
	case *js.DotExpr:
		vs = appendExprVars(vs, expr.X)
		vs = appendExprVars(vs, expr.Y)
	case *js.NewExpr:
		vs = appendExprVars(vs, expr.X)
		if expr.Args != nil {
			for _, item := range expr.Args.List {
				vs = appendExprVars(vs, item.Value)
			}
		}
	case *js.CallExpr:
		vs = appendExprVars(vs, expr.X)
		for _, item := range expr.Args.List {
			vs = appendExprVars(vs, item.Value)
		}
	case *js.UnaryExpr:
		vs = appendExprVars(vs, expr.X)
	case *js.BinaryExpr:
		vs = appendExprVars(vs, expr.X)
		vs = appendExprVars(vs, expr.Y)
	case *js.CondExpr:
		vs = appendExprVars(vs, expr.Cond)
		vs = appendExprVars(vs, expr.X)
		vs = appendExprVars(vs, expr.Y)
	case *js.YieldExpr:
		vs = appendExprVars(vs, expr.X)
	case *js.CommaExpr:
		for _, item := range expr.List {
			vs = appendExprVars(vs, item)
		}
	case *js.ArrowFunc:
		for _, param := range expr.Params.List {
			vs = appendExprVars(vs, param.Default)
		}
		vs = append(vs, expr.Body.Scope.Undeclared...)
	case *js.FuncDecl:
		for _, param := range expr.Params.List {
			vs = appendExprVars(vs, param.Default)
		}
		vs = append(vs, expr.Body.Scope.Undeclared...)
	case *js.ClassDecl:
		vs = appendExprVars(vs, expr.Extends)
		for _, item := range expr.List {
			if item.StaticBlock != nil {
				vs = append(vs, item.StaticBlock.Scope.Undeclared...)
			} else if item.Method != nil {
				for _, param := range item.Method.Params.List {
					vs = appendExprVars(vs, param.Default)
				}
				vs = append(vs, item.Method.Body.Scope.Undeclared...)
			} else {
				if item.Field.Name.Private == nil && item.Field.Name.Computed != nil {
					vs = appendExprVars(vs, item.Field.Name.Computed)
				}
				if item.Field.Init != nil {
					vs = appendExprVars(vs, item.Field.Init)
				}
			}
		}
	}
	return vs
}

func addDefinition(decl *js.VarDecl, binding js.IBinding, value js.IExpr, forward bool) {
	if decl.TokenType != js.ErrorToken {
		// see if not already defined in variable declaration list
		// if forward is set, binding=value comes before decl, otherwise the reverse holds true
		vars := appendBindingVars(nil, binding)

		// remove variables in destination
	RemoveVarsLoop:
		for _, vbind := range vars {
			for i, item := range decl.List {
				if v, ok := item.Binding.(*js.Var); ok && item.Default == nil && v == vbind {
					v.Uses--
					decl.List = append(decl.List[:i], decl.List[i+1:]...)
					continue RemoveVarsLoop
				}
			}

			if value != nil {
				// variable declaration must be somewhere else, find and remove it
				for _, decl2 := range decl.Scope.Func.VarDecls {
					if !decl2.InForInOf {
						for i, item := range decl2.List {
							if v, ok := item.Binding.(*js.Var); ok && item.Default == nil && v == vbind {
								v.Uses--
								decl2.List = append(decl2.List[:i], decl2.List[i+1:]...)
								continue RemoveVarsLoop
							}
						}
					}
				}
			}
		}
	}

	// add declaration to destination
	item := js.BindingElement{Binding: binding, Default: value}
	if forward {
		decl.List = append([]js.BindingElement{item}, decl.List...)
	} else {
		decl.List = append(decl.List, item)
	}
}

func mergeVarDecls(dst, src *js.VarDecl, forward bool) {
	// Merge var declarations by moving declarations from src to dst. If forward is set, src comes first and dst after, otherwise the order is reverse.
	if forward {
		// reverse order so we can iterate from beginning to end, sometimes addDefinition may remove another declaration in the src list
		n := len(src.List) - 1
		for j := 0; j < len(src.List)/2; j++ {
			src.List[j], src.List[n-j] = src.List[n-j], src.List[j]
		}
	}
	for j := 0; j < len(src.List); j++ {
		addDefinition(dst, src.List[j].Binding, src.List[j].Default, forward)
	}
	src.List = src.List[:0]
}

func mergeVarDeclExprStmt(decl *js.VarDecl, exprStmt *js.ExprStmt, forward bool) bool {
	// Merge var declarations with an assignment expression. If forward is set than expr comes first and decl after, otherwise the order is reverse.
	if decl2, ok := exprStmt.Value.(*js.VarDecl); ok {
		// this happens when a variable declarations is converted to an expression due to hoisting
		mergeVarDecls(decl, decl2, forward)
		return true
	} else if commaExpr, ok := exprStmt.Value.(*js.CommaExpr); ok {
		n := 0
		for i := 0; i < len(commaExpr.List); i++ {
			item := commaExpr.List[i]
			if forward {
				item = commaExpr.List[len(commaExpr.List)-i-1]
			}
			if src, ok := item.(*js.VarDecl); ok {
				// this happens when a variable declarations is converted to an expression due to hoisting
				mergeVarDecls(decl, src, forward)
				n++
				continue
			} else if binaryExpr, ok := item.(*js.BinaryExpr); ok && binaryExpr.Op == js.EqToken {
				if v, ok := binaryExpr.X.(*js.Var); ok && v.Decl == js.VariableDecl {
					addDefinition(decl, v, binaryExpr.Y, forward)
					n++
					continue
				}
			}
			break
		}
		merge := n == len(commaExpr.List)
		if !forward {
			commaExpr.List = commaExpr.List[n:]
		} else {
			commaExpr.List = commaExpr.List[:len(commaExpr.List)-n]
		}
		return merge
	} else if binaryExpr, ok := exprStmt.Value.(*js.BinaryExpr); ok && binaryExpr.Op == js.EqToken {
		if v, ok := binaryExpr.X.(*js.Var); ok && v.Decl == js.VariableDecl {
			addDefinition(decl, v, binaryExpr.Y, forward)
			return true
		}
	}
	return false
}

func (m *jsMinifier) countHoistLength(ibinding js.IBinding) int {
	refs := appendBindingVars(nil, ibinding)
	if !m.o.KeepVarNames {
		return len(refs) * 2 // assume that var name will be of length one, +1 for the comma
	}

	n := 0
	for _, v := range refs {
		n += len(v.Data) + 1 // +1 for the comma when added to other declaration
	}
	return n
}

func (m *jsMinifier) hoistVars(body *js.BlockStmt) {
	// Hoist all variable declarations in the current module/function scope to the variable
	// declaration that reduces file size the most. All other declarations are converted to
	// expressions and their variable names are copied to the only remaining declaration.
	// This is possible because an ArrayBindingPattern and ObjectBindingPattern can be converted to
	// an ArrayLiteral or ObjectLiteral respectively, as they are supersets of the BindingPatterns.
	if 1 < len(body.Scope.VarDecls) {
		// Select which variable declarations will be hoisted (convert to expression) and which not
		best := 0
		scores := make([]int, len(body.Scope.VarDecls)) // savings if hoisting target
		hoist := make([]bool, len(body.Scope.VarDecls))
		for i, varDecl := range body.Scope.VarDecls {
			hoist[i] = true
			if varDecl.InForInOf {
				continue
			}

			// variable names in for-in or for-of cannot be removed
			n := 0        // total number of vars with decls
			score := 3    // "var"
			nArrays := 0  // of which lhs arrays
			nObjects := 0 // of which lhs objects
			hasDefinitions := false
			for _, item := range varDecl.List {
				if item.Default != nil {
					// move arrays/objects to the front (saves a space)
					if _, ok := item.Binding.(*js.BindingObject); ok {
						nObjects++
					} else if _, ok := item.Binding.(*js.BindingArray); ok {
						nArrays++
					}
					score -= m.countHoistLength(item.Binding) // var names and commas
					hasDefinitions = true
					n++
				}
			}
			if nArrays == 0 && nObjects == 0 {
				score++ // required space after var
			}
			if !hasDefinitions && varDecl.InFor {
				score-- // semicolon can be reused
			}
			if nObjects != 0 && !varDecl.InFor && nObjects == n {
				// required parenthesis around braces to not confound it with a block statement
				score -= 2
			}
			if score < scores[best] || body.Scope.VarDecls[best].InForInOf {
				// select var decl that reduces the least when hoist target
				best = i
			}
			if score < 0 {
				// don't hoist if it increases the amount of characters
				hoist[i] = false
			}
			scores[i] = score
		}
		if body.Scope.VarDecls[best].InForInOf {
			// no savings possible
			return
		}

		decl := body.Scope.VarDecls[best]
		if 10000 < len(decl.List) {
			return
		}
		hoist[best] = false

		// get original declarations
		orig := []*js.Var{}
		for _, item := range decl.List {
			orig = appendBindingVars(orig, item.Binding)
		}

		// hoist other variable declarations in this function scope but don't initialize yet
		j := 0
		var refs []*js.Var
		for i, varDecl := range body.Scope.VarDecls {
			if hoist[i] {
				varDecl.TokenType = js.ErrorToken
				for _, item := range varDecl.List {
					refs = appendBindingVars(refs[:0], item.Binding)
					bindingElements := make([]js.BindingElement, 0, len(refs))
				DeclaredLoop:
					for _, ref := range refs {
						for _, v := range orig {
							if ref == v {
								continue DeclaredLoop
							}
						}
						bindingElements = append(bindingElements, js.BindingElement{Binding: ref, Default: nil})
						orig = append(orig, ref)

						s := decl.Scope
						for s != nil && s != s.Func {
							s.AddUndeclared(ref)
							s = s.Parent
						}
						if item.Default != nil {
							ref.Uses++
						}
					}
					if i < best {
						// prepend
						decl.List = append(decl.List[:j], append(bindingElements, decl.List[j:]...)...)
						j += len(bindingElements)
					} else {
						// append
						decl.List = append(decl.List, bindingElements...)
					}
				}
			}
		}
	}
}

// runsCode returns true if evaluating the declaration may run other code, such as calls or getters. Reading a variable is assumed not to.
func runsCode(item js.BindingElement) bool {
	expr := item.Default
	if group, ok := expr.(*js.GroupExpr); ok {
		expr = group.X
	}
	_, isVar := expr.(*js.Var)
	return expr != nil && !isVar && hasSideEffects(expr) || hasBindingExpr(item.Binding)
}

// hasBindingExpr returns true if the binding has default values or computed property names.
func hasBindingExpr(ibinding js.IBinding) bool {
	switch binding := ibinding.(type) {
	case *js.BindingArray:
		for _, item := range binding.List {
			if item.Default != nil || hasBindingExpr(item.Binding) {
				return true
			}
		}
		return hasBindingExpr(binding.Rest)
	case *js.BindingObject:
		for _, item := range binding.List {
			if item.Key != nil && item.Key.IsComputed() || item.Value.Default != nil || hasBindingExpr(item.Value.Binding) {
				return true
			}
		}
	}
	return false
}

// moveDestructuringFront moves the first array/object binding to the front of the declaration list, but skips a binding whose initializer reads a variable declared by an earlier item (#939, #1067) or if the move could change the order in which code runs (#1108). It returns true if the first item is an array/object binding.
func moveDestructuringFront(decl *js.VarDecl) bool {
	var refs []*js.Var
	var bindings []*js.Var
	initialized := decl.TokenType != js.VarToken // let and const cannot be accessed before their declaration
	ranCode := false
	for i, item := range decl.List {
		if _, ok := item.Binding.(*js.Var); !ok {
			// is array or object assignment
			if i == 0 {
				return true
			}
			literal, ok := item.Default.(*js.LiteralExpr)
			isConstant := ok && literal.TokenType != js.ThisToken
			interferes := initialized && runsCode(item) || ranCode && !isConstant
			if item.Default != nil {
				refs = appendExprVars(refs[:0], item.Default)
				for _, ref := range refs {
					if slices.Contains(bindings, ref) {
						interferes = true
						break
					}
				}
			}
			if !interferes {
				// put current item to the front but otherwise maintain order
				copy(decl.List[1:], decl.List[:i])
				decl.List[0] = item
				return true
			}
		}
		bindings = appendBindingVars(bindings, item.Binding)
		initialized = initialized || item.Default != nil
		ranCode = ranCode || runsCode(item)
	}
	return false
}

func (m *jsMinifier) optimizeVarOrder(decl *js.VarDecl) {
	if decl.TokenType == js.VarToken {
		// rearrange to put array/object first
		start := 0
		if moveDestructuringFront(decl) {
			start = 1
		}

		// sort variable names to optimize gzip compression
		slices.SortStableFunc(decl.List[start:], func(a, b js.BindingElement) int {
			if a.Default == nil && b.Default == nil {
				// sort single-length variables names
				if va, ok := a.Binding.(*js.Var); ok && len(va.Data) == 1 {
					if vb, ok := b.Binding.(*js.Var); ok && len(vb.Data) == 1 {
						// sort by most used identifiers first, this is not in ASCII order
						A, B := m.renamer.identOrder[va.Data[0]], m.renamer.identOrder[vb.Data[0]]
						if A < B {
							return -1
						} else if B < A {
							return 1
						}
						return 0
					}
				}
			} else if a.Default == nil {
				return -1
			} else if b.Default == nil {
				return 1
			}
			return 0
		})
	} else if _, ok := decl.List[0].Binding.(*js.Var); ok {
		// rearrange to put array/object first for let or const assignment
		moveDestructuringFront(decl)
	}
}
