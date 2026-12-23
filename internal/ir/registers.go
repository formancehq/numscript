package ir

import (
	"fmt"
	"slices"
)

// regPool assigns each virtual Reg a physical bank index (0..maxReg-1),
// reusing an index once its Reg's last reference has been processed.
//
// Correctness of a plain linear scan (rather than full dataflow liveness
// analysis) hinges on IR control flow being forward-jump-only, which
// Assemble's patch-resolution pass already enforces ("backward jump to
// label" is a hard error): program order is then a superset of every
// possible runtime execution order, so a Reg's last *textual* reference is
// also its true last possible use, and freeing its slot right after is
// always safe — nothing later in the stream can reach back to read it.
//
// Assemble runs the instruction list through this twice: once in scanning
// mode (via newScanRegPool) purely to record each Reg's last-referenced
// instruction position, discarding everything else it produces, and once
// for real (via newAllocRegPool, seeded with that position map) to hand out
// and reuse physical slots. Freeing is deferred to instruction boundaries
// (endInstr), not individual references, so that two unrelated Regs which
// both happen to make their last appearance in the same instruction (e.g.
// dest and an operand) never get aliased onto the same physical slot before
// that instruction has finished reading them.
type regPool struct {
	name     string
	scanning bool
	curPos   int // current instruction position, set by the assembler driver

	// scanning mode: last instruction position, so far, referencing each Reg
	lastUse map[Reg]int

	// allocation mode
	indexByReg  map[Reg]byte
	freeList    []byte
	next        int
	pendingFree map[Reg]struct{} // regs to free once endInstr() runs for curPos
}

func newScanRegPool(name string) regPool {
	return regPool{name: name, scanning: true, lastUse: map[Reg]int{}}
}

func newAllocRegPool(name string, lastUse map[Reg]int) regPool {
	return regPool{
		name:        name,
		lastUse:     lastUse,
		indexByReg:  map[Reg]byte{},
		pendingFree: map[Reg]struct{}{},
	}
}

// endInstr frees every register whose last reference was curPos. Called by
// the assembler driver after an instruction has been fully assembled.
//
// The freed slots are pushed in ascending Reg order, not map order: freeList
// is popped as a stack, so the push order decides which physical slot the next
// allocation reuses, and ranging over the map directly made the same program
// assemble to different (equivalent) bytecode from one run to the next.
func (b *regPool) endInstr() {
	if len(b.pendingFree) == 0 {
		return
	}

	regs := make([]Reg, 0, len(b.pendingFree))
	for r := range b.pendingFree {
		regs = append(regs, r)
	}
	slices.Sort(regs)

	for _, r := range regs {
		b.freeList = append(b.freeList, b.indexByReg[r])
		delete(b.indexByReg, r)
		delete(b.pendingFree, r)
	}
}

func (b *regPool) index(r Reg) (byte, error) {
	if b.scanning {
		b.lastUse[r] = b.curPos
		return 0, nil
	}

	idx, ok := b.indexByReg[r]
	if !ok {
		var err error
		idx, err = b.takeSlot()
		if err != nil {
			return 0, err
		}
		b.indexByReg[r] = idx
	}

	if b.lastUse[r] == b.curPos {
		b.pendingFree[r] = struct{}{}
	}

	return idx, nil
}

func (b *regPool) takeSlot() (byte, error) {
	if n := len(b.freeList); n > 0 {
		idx := b.freeList[n-1]
		b.freeList = b.freeList[:n-1]
		return idx, nil
	}
	if b.next < maxReg {
		idx := byte(b.next)
		b.next++
		return idx, nil
	}
	return 0, fmt.Errorf("%w: more than %d registers live at once in the %s bank", ErrRegisterBankOverflow, maxReg, b.name)
}
