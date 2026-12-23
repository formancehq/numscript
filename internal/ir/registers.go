package ir

import (
	"fmt"
	"math"
	"slices"

	"github.com/formancehq/numscript/internal/vm"
)

// inputLoad describes an immutable input that defines its register exactly once.
type inputLoad struct {
	pos   int
	uses  int // total operand references, excluding the defining load
	op    vm.Opcode
	index uint16
}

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
// The scan records final references and finds reloadable inputs. During
// emission we release slots at instruction boundaries so unrelated registers
// used by the same instruction never alias.
type regPool struct {
	name     string
	scanning bool
	next     byte // next unused slot, capped at maxReg
	curPos   int  // current instruction position, set by the assembler driver

	// Shared between the scan and allocation passes.
	lastUse map[Reg]int
	inputs  map[Reg]inputLoad // nil when the bank cannot overflow

	// allocation mode
	indexByReg  map[Reg]byte
	freeList    []byte
	minUses     int              // lower bound on total uses among resident inputs
	pendingFree map[Reg]struct{} // regs to free once endInstr() runs for curPos
}

func newScanRegPool(name string) regPool {
	return regPool{name: name, scanning: true, lastUse: map[Reg]int{}}
}

func newAllocRegPool(name string, lastUse map[Reg]int) regPool {
	return regPool{
		name:        name,
		minUses:     math.MaxInt,
		lastUse:     lastUse,
		indexByReg:  map[Reg]byte{},
		pendingFree: map[Reg]struct{}{},
	}
}

// endInstr releases registers after their last reference and any temporary
// slots used to reload inputs for this instruction.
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

func (b *regPool) index(a *assembler, r Reg) (byte, error) {
	if b.scanning {
		if len(b.inputs) != 0 {
			if input, ok := b.inputs[r]; ok && input.pos != b.curPos {
				input.uses++
				b.inputs[r] = input
			}
		}
		b.lastUse[r] = b.curPos
		return 0, nil
	}

	idx, ok := b.indexByReg[r]
	if !ok {
		var err error
		idx, err = b.takeSlot(a.current)
		if err != nil {
			return 0, err
		}
		b.indexByReg[r] = idx
		if b.inputs != nil {
			if input, ok := b.inputs[r]; ok && input.pos != b.curPos {
				// A jump can skip this reload. Share it only within this
				// instruction, then reload again at each subsequent use.
				a.emitBC(input.op, idx, input.index)
				b.pendingFree[r] = struct{}{}
			}
		}
	}

	if b.lastUse[r] == b.curPos {
		b.pendingFree[r] = struct{}{}
	}

	return idx, nil
}

func (b *regPool) takeSlot(instr Instr) (byte, error) {
	if n := len(b.freeList); n > 0 {
		idx := b.freeList[n-1]
		b.freeList = b.freeList[:n-1]
		return idx, nil
	}
	if b.next < maxReg {
		idx := b.next
		b.next++
		return idx, nil
	}
	if len(b.inputs) != 0 {
		if idx, ok := b.evict(instr.sources()); ok {
			return idx, nil
		}
	}
	return 0, fmt.Errorf("%w: more than %d registers live at once in the %s bank", ErrRegisterBankOverflow, maxReg, b.name)
}

// evict prefers the input whose final use is furthest away. Protect every
// operand, including those the assembler hasn't resolved yet. Break ties by
// virtual register so map iteration order cannot affect the bytecode.
func (b *regPool) evict(operands []Reg) (byte, bool) {
	var victim Reg
	furthest := -1
	for r := range b.indexByReg {
		if _, ok := b.inputs[r]; !ok || slices.Contains(operands, r) {
			continue
		}
		if end := b.lastUse[r]; end > furthest || end == furthest && r < victim {
			victim, furthest = r, end
		}
	}
	if furthest < 0 {
		return 0, false
	}
	idx := b.indexByReg[victim]
	delete(b.indexByReg, victim)
	return idx, true
}

// admit reserves space for an incoming input. At a full bank, only
// displace a reloadable input with strictly fewer uses. Ordinary slot
// requests still use evict's last-use rule.
func (b *regPool) admit(incoming inputLoad) bool {
	if b.next < maxReg || len(b.freeList) > 0 {
		b.minUses = min(b.minUses, incoming.uses)
		return true
	}
	if incoming.uses <= 1 || incoming.uses <= b.minUses {
		return false
	}

	var victim Reg
	fewest, furthest := math.MaxInt, -1
	for r := range b.indexByReg {
		resident, ok := b.inputs[r]
		if !ok || resident.uses > fewest {
			continue
		}
		// Among equally frequent inputs, use the same deterministic
		// tie-breakers as evict.
		end := b.lastUse[r]
		if resident.uses < fewest || end > furthest || end == furthest && r < victim {
			victim, fewest, furthest = r, resident.uses, end
		}
	}
	// Removing the minimum or replacing it with a more frequent input
	// can only raise the true minimum. Keeping the old bound may cost
	// one extra scan, which refreshes it here.
	b.minUses = fewest
	if incoming.uses <= fewest {
		return false
	}
	b.freeList = append(b.freeList, b.indexByReg[victim])
	delete(b.indexByReg, victim)
	return true
}
