package forbidden

// This file covers the "not a time.* call" branches of the analyzer:
//   - a bare function call (Fun is *ast.Ident, not *ast.SelectorExpr),
//   - a selector where X isn't an Ident (chained call) with a forbidden name,
//   - a selector where X is an Ident but resolves to a non-time package
//     whose exported identifier shares a forbidden name.
// Each must produce no diagnostic.

import (
	pretendtime "forbidden/pretendtime"
)

type clockLike struct{}

func (clockLike) Now() int { return 0 }

// bareCall exercises the Fun-isn't-SelectorExpr branch.
func bareCall() int   { return bareHelper() }
func bareHelper() int { return 0 }

// A struct value whose Now() shadows the forbidden name. A selector call on
// an identifier that resolves to a variable (not a PkgName) hits the
// "Ident but not a PkgName" branch.
var instance = clockLike{}

func shadow() int { return instance.Now() }

// chained hits the "sel.X isn't an Ident" branch: the receiver of Now is
// itself a call expression, not an identifier.
func chained() int { return factory().Now() }

func factory() clockLike { return clockLike{} }

// A non-time package whose exported identifier shares a forbidden name
// hits the "PkgName but not time" branch.
func wrongPackage() int { return pretendtime.Now() }
