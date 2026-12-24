package ir

// A Peephole rewrites well-typed IR without mutating its input. It returns
// nil for no change and a non-nil empty slice to remove every instruction.
//
// A rewrite must preserve postings, metadata, the order and arguments of
// store reads, and the first error (including its payload).
type Peephole func([]Instr) []Instr

// Bound the work even if two individually terminating passes undo each other.
const maxOptimizeSweeps = 16

// DefaultPeepholes lists the passes in the order they run in each sweep.
func DefaultPeepholes() []Peephole {
	return nil
}

// Optimize applies the default passes until a sweep makes no changes or
// reaches the sweep limit. The result may share storage with the input.
func Optimize(instrs []Instr) []Instr {
	return optimize(instrs, DefaultPeepholes())
}

func optimize(instrs []Instr, passes []Peephole) []Instr {
	for range maxOptimizeSweeps {
		changed := false
		for _, pass := range passes {
			if next := pass(instrs); next != nil {
				instrs = next
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return instrs
}
