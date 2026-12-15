package prop

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPatternMatches(t *testing.T) {
	cases := []struct {
		pattern string
		account string
		want    bool
	}{
		{"users:*", "users:alice", true},
		{"users:*", "users", false},
		{"users:*", "users:alice:main", false},
		{"users:*:main", "users:alice:main", true},
		{"users:*:main", "users:alice:savings", false},
		{"*", "world", true},
		{"*", "users:alice", false},
		{"fees", "fees", true},
	}
	for _, c := range cases {
		require.Equal(t, c.want, ParsePattern(c.pattern).Matches(c.account), "%s ~ %s", c.pattern, c.account)
	}
	require.True(t, Pattern{All: true}.Matches("users:alice:main"))
}

func TestParseFileKinds(t *testing.T) {
	props, errs := ParseFile(`
prop a: success
inv b: bal(@x, USD/2) >= 0
step c: after(@x, USD/2) >= before(@x, USD/2)
`)
	require.Empty(t, errs)
	require.Equal(t, []PropKind{KindProp, KindInv, KindStep}, []PropKind{props[0].Kind, props[1].Kind, props[2].Kind})
}

func expand(t *testing.T, src string, universe ...string) (string, []string) {
	t.Helper()
	e, generics, errs := Expand(mustParse(t, src), universe)
	require.Empty(t, errs)
	return Dump(e), generics
}

func TestExpand(t *testing.T) {
	got, generics := expand(t, "forall @u in @users:*: bal(@u, USD/2) >= 0", "world", "users:bob", "users:alice", "users:alice:main")
	require.Equal(t, "bal(@users:alice, USD/2) >= 0 and bal(@users:bob, USD/2) >= 0 and bal(@users:*, USD/2) >= 0", got)
	require.Equal(t, []string{"users:*"}, generics)

	// account comparisons fold; the generic account differs from every known one
	got, generics = expand(t, "forall @x in accounts: @x != @world => bal(@x, USD/2) >= 0", "world", "a")
	require.Equal(t, "(true => bal(@a, USD/2) >= 0) and (false => bal(@world, USD/2) >= 0) and (true => bal(@<any>, USD/2) >= 0)", got)
	require.Equal(t, []string{"<any>"}, generics)

	// moved() substitutes both accounts
	got, _ = expand(t, "forall @u in @users:*: moved(@u, @u, USD/2) == 0", "users:a")
	require.Equal(t, "moved(@users:a, @users:a, USD/2) == 0 and moved(@users:*, @users:*, USD/2) == 0", got)

	// a pattern without a wildcard is just the account it names
	got, generics = expand(t, "forall @u in @fees: bal(@u, USD/2) >= 0", "fees", "world")
	require.Equal(t, "bal(@fees, USD/2) >= 0", got)
	require.Empty(t, generics)

	// no forall: only folding
	got, _ = expand(t, "@a == @a and success")
	require.Equal(t, "true and success", got)
}

func TestExpandErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"not (forall @u in accounts: bal(@u, USD/2) >= 0)", "1:6: forall is only allowed at the top of a formula, once"},
		{"(forall @u in accounts: true) => success", "1:2: forall is only allowed at the top of a formula, once"},
		{"forall @u in accounts: forall @v in accounts: true", "1:24: forall is only allowed at the top of a formula, once"},
		{"forall @u in @fees: true", "1:1: @fees matches no account the scripts name"},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			_, _, errs := Expand(mustParse(t, c.src), []string{"world"})
			require.Equal(t, []string{c.want}, errStrings(errs))
		})
	}
}

func TestParseQuantErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"forall @u:x in accounts: true", "1:8: a bound account is a plain name such as @u"},
		{"forall @u of accounts: true", "1:11: expected 'in' but found 'of'"},
		{"forall @u in users: true", "1:14: expected an account pattern such as @users:* or 'accounts' but found 'users'"},
		{"@a < @b", "1:4: an account can only be compared with == or != to another account, found '<'"},
		{"@a == 1", "1:7: expected an account but found '1'"},
		{"bal(@users:a*, USD/2) == 0", "1:5: an account segment is a name or a lone '*'"},
	}
	for _, c := range cases {
		t.Run(c.src, func(t *testing.T) {
			_, errs := ParseInline(c.src)
			require.Equal(t, []string{c.want}, errStrings(errs))
		})
	}
}

func TestCheckKind(t *testing.T) {
	check := func(kind PropKind, src string) []string {
		e, _, errs := Expand(mustParse(t, src), []string{"a"})
		require.Empty(t, errs)
		return errStrings(CheckKind(Property{Kind: kind, Name: "p"}, e))
	}
	require.Empty(t, check(KindInv, "bal(@a, USD/2) >= 0"))
	require.Equal(t, []string{"1:1: an invariant is about one ledger state: use bal(@a, USD/2), not before()"}, check(KindInv, "before(@a, USD/2) >= 0"))
	require.Equal(t, []string{"1:1: an invariant is about one ledger state: success and fails need a run"}, check(KindInv, "success"))
	require.Equal(t, []string{"1:1: an invariant is about one ledger state: delta() needs a run"}, check(KindInv, "delta(@a, USD/2) == 0"))
	require.Equal(t, []string{"1:1: bal() is for invariants (inv); about a run, use before() or after()"}, check(KindStep, "bal(@a, USD/2) >= 0"))
	require.Empty(t, check(KindStep, "after(@a, USD/2) >= before(@a, USD/2)"))

	require.Empty(t, check(KindProp, "$n >= 0"))
	require.Equal(t, []string{"1:1: an invariant is about one ledger state, which has no variables: it cannot name $n"}, check(KindInv, "$n >= 0"))
	require.Equal(t, []string{"1:1: this step is about every script: to name $n, scope it to one script with 'step p on <script>: ...'"}, check(KindStep, "$n >= 0"))
	e, _, _ := Expand(mustParse(t, "$n >= 0"), nil)
	require.Empty(t, CheckKind(Property{Kind: KindStep, Name: "p", Script: "deposit"}, e))
}

func TestEvalBal(t *testing.T) {
	e, _, _ := Expand(mustParse(t, "forall @u in @u:*: bal(@u, USD/2) >= 0"), []string{"u:a"})
	look := func(v int64) func(Atom) *big.Int {
		return func(a Atom) *big.Int {
			if a.Account == "u:a" {
				return big.NewInt(v)
			}
			return new(big.Int)
		}
	}
	require.True(t, Eval(e, look(0), true))
	require.False(t, Eval(e, look(-1), true))
}
