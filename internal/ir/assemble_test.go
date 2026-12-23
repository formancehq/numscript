package ir

import (
	"math/big"
	"testing"

	"github.com/formancehq/numscript/internal/vm"
	"github.com/stretchr/testify/require"
)

func TestAssemble_AddInt(t *testing.T) {
	// Three distinct virtual int registers map to the first three int-bank
	// indices in first-use order.
	prog, err := Assemble([]Instr{
		BinaryOp{Op: OpAddInt{}, Dest: 10, Left: 20, Right: 30},
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}

	instrs := prog.Instructions
	if len(instrs) != 1 {
		t.Fatalf("got %d instructions, want 1", len(instrs))
	}
	want := vm.Instruction{Opcode: byte(vm.Op_AddInt), A: 0, B: 1, C: 2}
	if instrs[0] != want {
		t.Errorf("got %+v, want %+v", instrs[0], want)
	}
}

func TestAssemble_AddInt_ReusesRegisterIndices(t *testing.T) {
	// A virtual register reused across operands/instructions keeps the same
	// bank index; new ones get fresh indices in first-use order.
	prog, err := Assemble([]Instr{
		// Reg 7 -> 0, Reg 8 -> 1 ; dest==left==7
		BinaryOp{Op: OpAddInt{}, Dest: 7, Left: 7, Right: 8},
		// Reg 9 -> 2 ; reuses 7->0 and 8->1
		BinaryOp{Op: OpAddInt{}, Dest: 9, Left: 7, Right: 8},
	})
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}

	got := prog.Instructions
	want := []vm.Instruction{
		{Opcode: byte(vm.Op_AddInt), A: 0, B: 0, C: 1},
		{Opcode: byte(vm.Op_AddInt), A: 2, B: 0, C: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d instructions, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("instr[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAssemble_Empty(t *testing.T) {
	prog, err := Assemble(nil)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if len(prog.Instructions) != 0 {
		t.Errorf("expected no instructions, got %d", len(prog.Instructions))
	}
}

func TestAssemble_MaxRegPerBank(t *testing.T) {
	prog, err := Assemble([]Instr{
		LoadStr{Dest: 0, Value: "USD/2"},
		LoadInt{Dest: 1, Value: *big.NewInt(10)},
		BinaryOp{Op: OpMakePortion{}, Left: 1, Right: 1, Dest: 3},
	})
	require.NoError(t, err)

	require.Equal(t, byte(1), prog.MaxRegString, "one str reg")
	require.Equal(t, byte(1), prog.MaxRegInt, "one int reg")
	require.Equal(t, byte(1), prog.MaxRegPortion, "one portion reg")
	require.Equal(t, byte(0), prog.MaxRegBool, "no bool reg")
}

// The bool value is in the opcode, so the two constants differ only there,
// and bool registers are indexed in their own bank. Neither constant is
// read again after being set, so the allocator frees the first one's slot
// right after it and reuses it for the second — they end up sharing bank
// index 0.
func TestAssemble_ConstBool(t *testing.T) {
	prog, err := Assemble([]Instr{
		LoadInt{Dest: 0, Value: *big.NewInt(1)},
		ConstBool{Dest: 1, Value: true},
		ConstBool{Dest: 2, Value: false},
	})
	require.NoError(t, err)

	require.Equal(t, []vm.Instruction{
		vm.NewBC(vm.Op_LoadInt, 0, 0),
		{Opcode: byte(vm.Op_ConstTrue), A: 0, B: 0xFF, C: 0xFF},
		{Opcode: byte(vm.Op_ConstFalse), A: 0, B: 0xFF, C: 0xFF},
	}, prog.Instructions)

	require.Equal(t, byte(1), prog.MaxRegInt)
	require.Equal(t, byte(1), prog.MaxRegBool)
}

// 255 registers per bank, because 0xFF is the "operand unset" sentinel. The
// allocator reuses a slot once its register's last reference has passed, so
// the cap is only reachable when that many registers are genuinely live at
// once — not merely ever defined (see TestAssemble_SingleUseRegistersDontAccumulate).
func TestAssemble_RegisterBankOverflow(t *testing.T) {
	// liveInts defines n distinct int registers, then reads every one of
	// them back (via CheckEnoughFunds, which takes two int operands and
	// produces no destination register, so the read-back itself never adds
	// extra pressure), so all n stay simultaneously live right up until the
	// last definition runs — the peak liveness a real allocator has to
	// accommodate.
	liveInts := func(n int) []Instr {
		instrs := make([]Instr, 0, 2*n)
		for i := range n {
			instrs = append(instrs, LoadInt{Dest: Reg(i), Value: *big.NewInt(int64(i))})
		}
		for i := range n {
			instrs = append(instrs, CheckEnoughFunds{Got: Reg(i), Needed: Reg(i)})
		}
		return instrs
	}

	t.Run("255 simultaneously live registers fit", func(t *testing.T) {
		prog, err := Assemble(liveInts(255))
		require.NoError(t, err)
		require.Equal(t, byte(255), prog.MaxRegInt)
	})

	t.Run("256 simultaneously live registers do not", func(t *testing.T) {
		_, err := Assemble(liveInts(256))
		require.ErrorContains(t, err, "register bank overflow")
	})

	t.Run("banks are counted separately", func(t *testing.T) {
		instrs := liveInts(255)
		for i := range 255 {
			instrs = append(instrs, LoadStr{Dest: Reg(2000 + i), Value: "x"})
		}
		for i := range 255 {
			instrs = append(instrs, AssertSameAsset{Left: Reg(2000 + i), Right: Reg(2000 + i)})
		}
		_, err := Assemble(instrs)
		require.NoError(t, err)
	})
}

// Unlike liveInts above, each register here is used exactly once, at
// definition, and never read again — so however many are defined, only one
// physical slot is ever needed at a time.
func TestAssemble_SingleUseRegistersDontAccumulate(t *testing.T) {
	instrs := make([]Instr, 300)
	for i := range instrs {
		instrs[i] = LoadInt{Dest: Reg(i), Value: *big.NewInt(int64(i))}
	}
	prog, err := Assemble(instrs)
	require.NoError(t, err)
	require.Equal(t, byte(1), prog.MaxRegInt)
}

func TestAssemble_JmpDelta(t *testing.T) {
	t.Run("delta counts the instructions skipped", func(t *testing.T) {
		prog, err := Assemble([]Instr{
			ConstBool{Dest: 0, Value: true},         // 0
			JmpIfFalse{Cond: 0, Target: "end"},      // 1
			LoadInt{Dest: 1, Value: *big.NewInt(1)}, // 2
			LoadInt{Dest: 2, Value: *big.NewInt(2)}, // 3
			LabelMarker{Label: "end"},               // -> 4
		})
		require.NoError(t, err)

		require.Equal(t, vm.NewBC(vm.Op_JmpIfFalse, 0, 2), prog.Instructions[1])
	})

	// the two conditional jumps differ only in the opcode
	t.Run("jmp_if_true emits its own opcode", func(t *testing.T) {
		prog, err := Assemble([]Instr{
			ConstBool{Dest: 0, Value: true},
			JmpIfTrue{Cond: 0, Target: "end"},
			LoadInt{Dest: 1, Value: *big.NewInt(1)},
			LabelMarker{Label: "end"},
		})
		require.NoError(t, err)

		require.Equal(t, vm.NewBC(vm.Op_JmpIfTrue, 0, 1), prog.Instructions[1])
	})

	t.Run("jump to the immediately following instruction has delta 0", func(t *testing.T) {
		prog, err := Assemble([]Instr{
			ConstBool{Dest: 0, Value: true},
			JmpIfFalse{Cond: 0, Target: "end"},
			LabelMarker{Label: "end"},
			LoadInt{Dest: 1, Value: *big.NewInt(1)},
		})
		require.NoError(t, err)

		require.Equal(t, vm.NewBC(vm.Op_JmpIfFalse, 0, 0), prog.Instructions[1])
	})

	t.Run("backward jump is rejected", func(t *testing.T) {
		_, err := Assemble([]Instr{
			LabelMarker{Label: "start"},
			ConstBool{Dest: 0, Value: true},
			JmpIfFalse{Cond: 0, Target: "start"},
		})
		require.ErrorContains(t, err, "backward jump")
	})

	t.Run("duplicate label is rejected", func(t *testing.T) {
		_, err := Assemble([]Instr{
			ConstBool{Dest: 0, Value: true},
			JmpIfFalse{Cond: 0, Target: "end"},
			LabelMarker{Label: "end"},
			LoadInt{Dest: 1, Value: *big.NewInt(1)},
			LabelMarker{Label: "end"},
		})
		require.ErrorContains(t, err, "duplicate label")
	})

	t.Run("jump to itself is rejected", func(t *testing.T) {
		_, err := Assemble([]Instr{
			ConstBool{Dest: 0, Value: true},
			LabelMarker{Label: "self"},
			JmpIfTrue{Cond: 0, Target: "self"},
		})
		require.ErrorContains(t, err, "backward jump")
	})

	t.Run("unconditional jmp patches its delta", func(t *testing.T) {
		prog, err := Assemble([]Instr{
			Jmp{Target: "end"},
			LoadInt{Dest: 0, Value: *big.NewInt(0)},
			LabelMarker{Label: "end"},
		})
		require.NoError(t, err)

		// one instruction (the load) sits between the jump and the label
		require.Equal(t, vm.NewBC(vm.Op_Jmp, 0, 1), prog.Instructions[0])
	})

	t.Run("backward unconditional jmp is rejected", func(t *testing.T) {
		_, err := Assemble([]Instr{
			LabelMarker{Label: "start"},
			Jmp{Target: "start"},
		})
		require.ErrorContains(t, err, "backward jump")
	})
}

func TestAssemble_ReloadAfterJump(t *testing.T) {
	instrs := []Instr{
		LoadStr{Dest: maxReg + 2, Value: "USD"},
		SetCurrentAsset{Asset: maxReg + 2},
	}
	for i := range maxReg {
		instrs = append(instrs, LoadVar{Dest: Reg(i), Typ: VarInt{}, Index: i})
	}
	// The extra constant displaces the input with the furthest last use.
	// The jump skips one use of that input, so it must be reloaded again
	// at the label. Each check needs just one load for both operands.
	const last = maxReg - 1
	instrs = append(instrs,
		LoadInt{Dest: maxReg},
		ConstBool{Dest: maxReg + 1, Value: true},
		JmpIfTrue{Cond: maxReg + 1, Target: "end"},
		CheckEnoughFunds{Got: last, Needed: last},
	)
	for i := range last {
		instrs = append(instrs, CheckEnoughFunds{Got: Reg(i), Needed: Reg(i)})
	}
	instrs = append(instrs, LabelMarker{Label: "end"}, CheckEnoughFunds{Got: last, Needed: last})
	p, err := Assemble(instrs)
	require.NoError(t, err)
	require.NoError(t, vm.Verify(p))
	code := p.Instructions[2+maxReg:]
	require.Equal(t, vm.NewBC(vm.Op_LoadInt, last, 0), code[0])
	require.Equal(t, vm.NewBC(vm.Op_JmpIfTrue, 0, last+2), code[2])
	require.Equal(t, vm.NewBC(vm.Op_LoadVarInt, last, last), code[3])
	require.Equal(t, vm.Instruction{Opcode: byte(vm.Op_CheckEnoughFunds), A: last, B: last, C: maxReg}, code[4])
	require.Equal(t, vm.NewBC(vm.Op_LoadVarInt, code[len(code)-1].A, last), code[len(code)-2])
}

func TestAssemble_ProtectsInputOperands(t *testing.T) {
	// At the add, only two inputs are reloadable. The one used by the
	// add has the later last use, but the other must give up its slot.
	instrs := []Instr{
		LoadVar{Dest: 0, Typ: VarInt{}, Index: 0},
		LoadVar{Dest: 1, Typ: VarInt{}, Index: 1},
	}
	for i := 2; i < maxReg; i++ {
		instrs = append(instrs, LoadInt{Dest: Reg(i)})
	}
	instrs = append(instrs, BinaryOp{Op: OpAddInt{}, Dest: maxReg, Left: 0, Right: 2})
	for i := 1; i < maxReg; i++ {
		instrs = append(instrs, AssertNonNegativeAmount{Amount: Reg(i)})
	}
	instrs = append(instrs, AssertNonNegativeAmount{Amount: 0})
	p, err := Assemble(instrs)
	require.NoError(t, err)
	require.NoError(t, vm.Verify(p))
	require.Equal(t, vm.Instruction{Opcode: byte(vm.Op_AddInt), A: 1, B: 0, C: 2}, p.Instructions[maxReg])
	require.Equal(t, vm.NewBC(vm.Op_LoadVarInt, 1, 1), p.Instructions[maxReg+1])
}

func TestAssemble_CannotReloadReassignedInput(t *testing.T) {
	for _, overwrite := range []Instr{
		LoadStr{Dest: 0, Value: "new"},
		LoadVar{Dest: 0, Typ: VarStr{}, Index: 1},
	} {
		instrs := []Instr{LoadVar{Dest: 0, Typ: VarStr{}, Index: 0}, overwrite}
		for i := 1; i <= maxReg; i++ {
			instrs = append(instrs, LoadStr{Dest: Reg(i), Value: "x"})
		}
		for i := range maxReg {
			instrs = append(instrs, SetCurrentAsset{Asset: Reg(i)})
		}
		_, err := Assemble(instrs)
		require.ErrorIs(t, err, ErrRegisterBankOverflow)
	}
}

// Crossing the instruction limit only enables tracking. These loads have
// disjoint lifetimes, so they should keep their original eager bytecode.
func TestAssemble_InputFastPath(t *testing.T) {
	var instrs []Instr
	var want []vm.Instruction
	for i := range maxReg + 1 {
		instrs = append(instrs, LoadVar{Dest: Reg(i), Typ: VarStr{}, Index: i})
		want = append(want, vm.NewBC(vm.Op_LoadVarStr, 0, uint16(i)))
	}

	short, err := scanRegUsage(instrs[:maxReg])
	require.NoError(t, err)
	require.Nil(t, short.inputs)

	long, err := scanRegUsage(instrs)
	require.NoError(t, err)
	a := newAssembler(&long)
	require.NotEmpty(t, a.strings.inputs)
	require.Nil(t, a.ints.inputs)

	for _, n := range []int{maxReg, maxReg + 1} {
		p, err := Assemble(instrs[:n])
		require.NoError(t, err)
		require.Equal(t, want[:n], p.Instructions)
		require.Equal(t, byte(1), p.MaxRegString)
	}
}

func TestAssemble_PrefersFrequentIncomingInput(t *testing.T) {
	// All slots are busy. Inputs 1 and 2 have just one use, at the same
	// instruction. Input 0 has two uses and lives longest.
	instrs := []Instr{
		LoadVar{Dest: 0, Typ: VarStr{}, Index: 0},
		LoadVar{Dest: 1, Typ: VarStr{}, Index: 1},
		LoadVar{Dest: 2, Typ: VarStr{}, Index: 2},
	}
	for i := 3; i < maxReg; i++ {
		instrs = append(instrs, LoadStr{Dest: Reg(i), Value: "USD"})
	}
	instrs = append(instrs, LoadVar{Dest: maxReg, Typ: VarStr{}, Index: 3})
	for i := 3; i < maxReg; i++ {
		instrs = append(instrs, SetCurrentAsset{Asset: Reg(i)})
	}
	instrs = append(instrs,
		SetCurrentAsset{Asset: maxReg},
		SetCurrentAsset{Asset: maxReg},
		AssertSameAsset{Left: 1, Right: 2},
		SetCurrentAsset{Asset: 0},
		SetCurrentAsset{Asset: 0},
	)
	p, err := Assemble(instrs)
	require.NoError(t, err)
	require.NoError(t, vm.Verify(p))

	// Break the tie by virtual ID. Only input 1 needs a reload.
	require.Equal(t, vm.NewBC(vm.Op_LoadVarStr, 1, 3), p.Instructions[maxReg])
	require.Len(t, p.Instructions, len(instrs)+1)
	check := len(p.Instructions) - 3
	require.Equal(t, vm.NewBC(vm.Op_LoadVarStr, p.Instructions[check].A, 1), p.Instructions[check-1])
}

func TestAssemble_DefersIncomingInput(t *testing.T) {
	for _, first := range []Instr{
		LoadVar{Dest: 0, Typ: VarInt{}, Index: 0},
		LoadInt{Dest: 0},
	} {
		// Input 0 (when present) and the incoming input each have two
		// total uses, even though one use of 0 has already happened.
		instrs := []Instr{first, AssertNonNegativeAmount{Amount: 0}}
		for i := 1; i < maxReg; i++ {
			instrs = append(instrs, LoadInt{Dest: Reg(i)})
		}
		instrs = append(instrs, LoadVar{Dest: maxReg, Typ: VarInt{}, Index: 1})
		for i := range maxReg {
			instrs = append(instrs, AssertNonNegativeAmount{Amount: Reg(i)})
		}
		instrs = append(instrs, AssertNonNegativeAmount{Amount: maxReg}, AssertNonNegativeAmount{Amount: maxReg})
		p, err := Assemble(instrs)
		require.NoError(t, err)
		require.NoError(t, vm.Verify(p))
		require.Len(t, p.Instructions, len(instrs)+1)
		tail := p.Instructions[len(p.Instructions)-4:]
		require.Equal(t, vm.NewBC(vm.Op_LoadVarInt, tail[1].A, 1), tail[0])
		require.Equal(t, vm.NewBC(vm.Op_LoadVarInt, tail[3].A, 1), tail[2])
	}
}

// Fill the integer bank, replace its unique minimum, then reuse a freed
// slot for a less frequent input. Both changes must allow later admissions.
func TestRegPool_InputUseBound(t *testing.T) {
	bank := newAllocRegPool("int", map[Reg]int{})
	bank.inputs = map[Reg]inputLoad{}
	load := func(r Reg, uses int) {
		t.Helper()
		input := inputLoad{uses: uses}
		bank.inputs[r] = input
		bank.lastUse[r] = int(r) + 1
		require.True(t, bank.admit(input))
		_, err := bank.index(&assembler{}, r)
		require.NoError(t, err)
	}
	load(0, 1)
	for i := 1; i < maxReg; i++ {
		load(Reg(i), 3)
	}
	require.Equal(t, 1, bank.minUses)

	// The old bound is still safe after replacing 0. The next scan
	// discovers that every resident now has at least three uses.
	load(maxReg, 4)
	require.NotContains(t, bank.indexByReg, Reg(0))
	require.False(t, bank.admit(inputLoad{uses: 2}))
	require.Equal(t, 3, bank.minUses)

	bank.pendingFree[1] = struct{}{}
	bank.endInstr()
	load(maxReg+1, 1)
	require.Equal(t, 1, bank.minUses)
	load(maxReg+2, 2)
	require.NotContains(t, bank.indexByReg, Reg(maxReg+1))
}
