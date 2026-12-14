// Package prop is the property DSL of the prover: a boolean formula over the
// balances and flows of a script run. It parses, dumps, typechecks, lowers to
// smt terms and evaluates formulas.
package prop

import (
	"fmt"
	"math/big"

	"github.com/formancehq/numscript/internal/parser"
)

type Error struct {
	Range parser.Range
	Msg   string
}

func (e Error) Error() string {
	return fmt.Sprintf("%d:%d: %s", e.Range.Start.Line+1, e.Range.Start.Character+1, e.Msg)
}

type AtomKind int

const (
	Before AtomKind = iota
	After
	Sent
	Received
	Moved
	// Bal is the balance of an account in a ledger state. It appears only in
	// invariants (KindInv), which are formulas over one state.
	Bal
	// Var is a number variable of the script, `$n`. It appears only in
	// properties about one script: a prop, or a step scoped with `on`.
	Var
)

var atomKindNames = [...]string{"before", "after", "sent", "received", "moved", "bal", "var"}

func (k AtomKind) String() string { return atomKindNames[k] }

// Atom is a quantity of the run. Accounts are bare names, without the '@';
// an account given by an account variable of the script is its name with
// the '$' ("$src"), which no account name can be. Account2 is set for Moved
// only. A Var atom has only Var, the number variable's name without the '$'.
type Atom struct {
	Kind     AtomKind
	Account  string
	Account2 string
	Asset    string
	Var      string
}

func (a Atom) String() string {
	if a.Kind == Var {
		return "$" + a.Var
	}
	if a.Kind == Moved {
		return fmt.Sprintf("moved(%s, %s, %s)", AccountText(a.Account), AccountText(a.Account2), a.Asset)
	}
	return fmt.Sprintf("%s(%s, %s)", a.Kind, AccountText(a.Account), a.Asset)
}

// IsVarAccount says whether an account of the AST is an account variable,
// and gives the variable's name without the '$'.
func IsVarAccount(account string) (string, bool) {
	if len(account) > 1 && account[0] == '$' {
		return account[1:], true
	}
	return "", false
}

// AccountText is an account of the AST as the DSL writes it: `@name`, or
// `$name` for an account variable.
func AccountText(account string) string {
	if _, ok := IsVarAccount(account); ok {
		return account
	}
	return "@" + account
}

type Expr interface {
	GetRange() parser.Range
	expr()
}

type UnaryOp int

const (
	Neg UnaryOp = iota
	Not
)

type BinaryOp int

const (
	Add BinaryOp = iota
	Sub
	Mul
	Div
	Mod
	Eq
	Ne
	Lt
	Le
	Gt
	Ge
	And
	Or
	Implies
	Iff
)

var binaryOpNames = [...]string{"+", "-", "*", "/", "%", "==", "!=", "<", "<=", ">", ">=", "and", "or", "=>", "<=>"}

func (op BinaryOp) String() string { return binaryOpNames[op] }

type (
	IntLit struct {
		parser.Range
		Value *big.Int
	}
	BoolLit struct {
		parser.Range
		Value bool
	}
	Success  struct{ parser.Range }
	Fails    struct{ parser.Range }
	AtomExpr struct {
		parser.Range
		Atom Atom
	}
	Unary struct {
		parser.Range
		Op UnaryOp
		X  Expr
	}
	Binary struct {
		parser.Range
		Op   BinaryOp
		L, R Expr
	}
	MinMax struct {
		parser.Range
		IsMax bool
		Args  []Expr
	}
	// Delta is after - before of the same account and asset.
	Delta struct {
		parser.Range
		Account string
		Asset   string
	}
	// Forall binds Var (a bare account name) to every account matching
	// Pattern. It is only allowed at the top of a formula and is eliminated by
	// Expand before typechecking, lowering or evaluation.
	Forall struct {
		parser.Range
		Var     string
		Pattern Pattern
		Body    Expr
	}
	// AccountCmp compares two account names. Expand folds it to a BoolLit,
	// unless a side is an account variable.
	AccountCmp struct {
		parser.Range
		L, R string
		Eq   bool
	}
)

func (*IntLit) expr()     {}
func (*BoolLit) expr()    {}
func (*Success) expr()    {}
func (*Fails) expr()      {}
func (*AtomExpr) expr()   {}
func (*Unary) expr()      {}
func (*Binary) expr()     {}
func (*MinMax) expr()     {}
func (*Delta) expr()      {}
func (*Forall) expr()     {}
func (*AccountCmp) expr() {}

// PropKind says how a property is checked.
type PropKind int

const (
	// KindProp is a property of one run of one script (`prop`).
	KindProp PropKind = iota
	// KindInv is a state invariant (`inv`): a formula over bal() that must
	// hold in every ledger state reachable by running the scripts.
	KindInv
	// KindStep is a property of one run of any script, from any state that
	// satisfies the invariants (`step`).
	KindStep
)

var propKindNames = [...]string{"prop", "inv", "step"}

func (k PropKind) String() string { return propKindNames[k] }

type Property struct {
	Kind PropKind
	Name string
	// Script scopes a step to one script of a system (`step name on
	// <script>:`), by its file base name. It is "" for every other property.
	Script  string
	Formula Expr
	Range   parser.Range
}
