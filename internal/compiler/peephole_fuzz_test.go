package compiler_test

import (
	"math/big"
	"testing"

	"github.com/formancehq/numscript/internal/funds"
	"github.com/formancehq/numscript/internal/gen"
)

// Generate complete scripts and matching inputs so mutations reach the
// optimizer and VM instead of mostly failing in the parser.
func FuzzPeepholes(f *testing.F) {
	f.Add([]byte{0})  // save
	f.Add([]byte{55}) // oneof
	f.Add([]byte{17}) // variable portions
	f.Add([]byte{5})  // division and mismatched assets

	f.Fuzz(func(t *testing.T, data []byte) {
		g := gen.Generate(gen.RandFromBytes(data))
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("flags %v, vars %v\n%s", g.Flags, g.Vars, g.Script)
			}
		})

		// The generator supplies only unscoped, uncolored balances.
		store := e2eStore{
			balances: make(map[funds.PairKey]*big.Int, len(g.Balances)),
			metadata: make(map[e2eMetaKey]string, len(g.Metadata)),
		}
		for k, amount := range g.Balances {
			store.balances[funds.PairKey{Account: k.Account, Asset: k.Asset}] = amount
		}
		for k, value := range g.Metadata {
			store.metadata[e2eMetaKey{account: k.Account, key: k.Key}] = value
		}

		checkPeepholes(t, g.Script, g.Flags, g.Vars, store)
	})
}
