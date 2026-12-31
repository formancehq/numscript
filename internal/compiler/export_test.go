package compiler

import (
	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/parser"
)

// LowerForTest lets the differential tests run both paths from the same IR
// without exposing an optimizer option in the compiler.
func LowerForTest(program parser.Program, flags map[string]struct{}) (VarsEncoder, []ir.Instr, error) {
	p, err := compileProgramToIR(program, flags)
	return p.varsEncoder, p.instructions, err
}
