package ir

import (
	"fmt"
	"math"
	"math/big"

	"github.com/formancehq/numscript/internal/vm"
)

const maxReg = 0xFF

// CapacityError is a capacity bound of the bytecode encoding that a script
// exceeded. It is not a semantic rejection of the script, nor a defect in the
// IR. The compiler tells the two apart by this type, so every bound must be
// declared with it.
type CapacityError string

func (e CapacityError) Error() string { return string(e) }

const (
	// ErrRegisterBankOverflow is the assembler refusing a program that needs
	// more than maxReg simultaneously-live registers in one bank — the
	// instruction encoding's one-byte operand limit.
	ErrRegisterBankOverflow CapacityError = "register bank overflow"

	// ErrJumpOverflow is the assembler refusing a jump whose forward offset does
	// not fit the encoding's uint16 operand.
	ErrJumpOverflow CapacityError = "jump overflow"

	// ErrConstantPoolOverflow is the assembler refusing a program with more
	// distinct constants in one pool than a uint16 pool index can address.
	ErrConstantPoolOverflow CapacityError = "constant pool overflow"

	// ErrVariablePoolOverflow reports a variable index that cannot be encoded in
	// the two-byte operand of a load instruction.
	ErrVariablePoolOverflow CapacityError = "variable pool overflow"
)

type constPool[T any] struct {
	name         string
	indexByValue map[string]uint16
	items        []T
	toString     func(T) string
}

func newConstPool[T any](name string, toString func(T) string) constPool[T] {
	return constPool[T]{
		name:         name,
		indexByValue: map[string]uint16{},
		toString:     toString,
	}
}

func (p *constPool[T]) alloc(item T) (uint16, error) {
	strValue := p.toString(item)
	index, ok := p.indexByValue[strValue]
	if !ok {
		l := len(p.items)
		if l > math.MaxUint16 {
			return 0, fmt.Errorf("%w: more than %d %s constants", ErrConstantPoolOverflow, math.MaxUint16+1, p.name)
		}
		index = uint16(l)
		p.indexByValue[strValue] = index
		p.items = append(p.items, item)
	}

	return index, nil
}

type patch struct {
	Label Label
	index int
	// delta is the forward jump offset, relative to the instruction following index
	getInstruction func(delta uint16) vm.Instruction
}

// assembler lowers IR instructions into a vm.Program.
type assembler struct {
	instructions []vm.Instruction
	current      Instr

	patches []patch
	labels  map[Label]int

	// one register bank per VM register bank
	ints     regPool
	strings  regPool
	Portions regPool
	bools    regPool

	intsPool    constPool[big.Int]
	stringsPool constPool[string]
}

// newAssembler builds an assembler over fresh int/string/portion/bool
// register pools — scanning ones if lastUse is nil (see regPool's doc
// comment), real allocating ones (seeded with lastUse) otherwise.
func newAssembler(lastUse *regUsage) *assembler {
	a := &assembler{
		labels: map[Label]int{},

		intsPool: newConstPool("int", func(i big.Int) string {
			return i.String()
		}),
		stringsPool: newConstPool("string", func(s string) string {
			return s
		}),
	}

	if lastUse == nil {
		a.ints = newScanRegPool("int")
		a.strings = newScanRegPool("string")
		a.Portions = newScanRegPool("portion")
		a.bools = newScanRegPool("bool")
	} else {
		a.ints = newAllocRegPool("int", lastUse.ints)
		a.strings = newAllocRegPool("string", lastUse.strings)
		a.Portions = newAllocRegPool("portion", lastUse.portions)
		a.bools = newAllocRegPool("bool", lastUse.bools)
		// A bank that fits every virtual register cannot need eviction.
		if len(lastUse.ints) > maxReg {
			a.ints.inputs = lastUse.inputs
		}
		if len(lastUse.strings) > maxReg {
			a.strings.inputs = lastUse.inputs
		}
	}

	return a
}

// setPos moves every bank's current instruction position, used to key
// live-range tracking (see regPool's doc comment).
func (a *assembler) setPos(pos int) {
	a.ints.curPos = pos
	a.strings.curPos = pos
	a.Portions.curPos = pos
	a.bools.curPos = pos
}

// endInstr frees, in every bank, any register whose last reference was the
// instruction just assembled.
func (a *assembler) endInstr() {
	a.ints.endInstr()
	a.strings.endInstr()
	a.Portions.endInstr()
	a.bools.endInstr()
}

type regUsage struct {
	inputs                         map[Reg]inputLoad
	ints, strings, portions, bools map[Reg]int
}

// scanRegUsage dry-runs instrs through the same assemble() dispatch used for
// real emission. Keep the final reference positions and the input loads
// that can be repeated safely. Discard the emitted instructions and pools.
func scanRegUsage(instrs []Instr) (regUsage, error) {
	scan := newAssembler(nil)
	// Each instruction defines at most one register per bank, and valid
	// IR defines every register before use. Short programs need only
	// the existing last-use scan.
	var inputs map[Reg]inputLoad
	if len(instrs) > maxReg {
		// Virtual register IDs are unique across banks.
		inputs = make(map[Reg]inputLoad)
		scan.ints.inputs = inputs
		scan.strings.inputs = inputs
	}
	for i, instr := range instrs {
		scan.setPos(i)
		// IR registers can be reassigned. Any later write disqualifies
		// the original load, even if the write occurs on just one path.
		if len(inputs) != 0 {
			for _, dest := range instr.dests() {
				delete(inputs, dest)
			}
		}
		if err := instr.assemble(scan); err != nil {
			return regUsage{}, err
		}
		// no endInstr(): scanning mode never frees, it only records
	}
	return regUsage{
		inputs:   inputs,
		ints:     scan.ints.lastUse,
		strings:  scan.strings.lastUse,
		portions: scan.Portions.lastUse,
		bools:    scan.bools.lastUse,
	}, nil
}

func Assemble(instrs []Instr) (vm.Program, error) {
	lastUse, err := scanRegUsage(instrs)
	if err != nil {
		return vm.Program{}, err
	}

	a := newAssembler(&lastUse)
	for i, instr := range instrs {
		a.setPos(i)
		a.current = instr
		if err := instr.assemble(a); err != nil {
			return vm.Program{}, err
		}
		a.endInstr()
	}

	// now we run the patches
	for _, patch := range a.patches {
		labelIndex, ok := a.labels[patch.Label]
		if !ok {
			return vm.Program{}, fmt.Errorf("missing label declaration of `%s`", string(patch.Label))
		}

		next := patch.index + 1
		if labelIndex < next {
			return vm.Program{}, fmt.Errorf("backward jump to label `%s`: jumps must go forward", string(patch.Label))
		}

		delta := labelIndex - next
		if delta > math.MaxUint16 {
			return vm.Program{}, fmt.Errorf("%w: a jump spans more than %d instructions", ErrJumpOverflow, math.MaxUint16)
		}

		a.instructions[patch.index] = patch.getInstruction(uint16(delta))
	}

	return vm.Program{
		Instructions: a.instructions,
		StringsPool:  a.stringsPool.items,
		IntsPool:     a.intsPool.items,

		MaxRegString:  byte(a.strings.next),
		MaxRegPortion: byte(a.Portions.next),
		MaxRegInt:     byte(a.ints.next),
		MaxRegBool:    byte(a.bools.next),

		Version: vm.CurrentBytecodeVersion,
	}, nil
}

func (as *assembler) intReg(r Reg) (byte, error)     { return as.ints.index(as, r) }
func (as *assembler) strReg(r Reg) (byte, error)     { return as.strings.index(as, r) }
func (as *assembler) portionReg(r Reg) (byte, error) { return as.Portions.index(as, r) }
func (as *assembler) boolReg(r Reg) (byte, error)    { return as.bools.index(as, r) }

func (as *assembler) optionalReg(
	regPool func(*assembler, Reg) (byte, error),
	Reg *Reg,
) (byte, error) {
	if Reg == nil {
		return maxReg, nil
	} else {
		reg_, err := regPool(as, *Reg)
		if err != nil {
			return 0, err
		}
		return reg_, nil
	}

}

func (as *assembler) emit(op vm.Opcode, a, b, c byte) {
	as.instructions = append(as.instructions, vm.Instruction{
		Opcode: byte(op),
		A:      a,
		B:      b,
		C:      c,
	})
}

func (as *assembler) emitBC(op vm.Opcode, a byte, bc uint16) {
	as.instructions = append(as.instructions, vm.NewBC(op, a, bc))
}

// regResolver maps a virtual register to a concrete bank index. op sigs hold
// these as method expressions ((*assembler).intReg, ...) so that a sig is a
// static description of an op, independent of any assembler instance.
type regResolver = func(*assembler, Reg) (byte, error)

type unaryOpSig struct {
	opcode vm.Opcode
	dest   regResolver
	arg    regResolver
}

// copySig is the shape every bank copy shares: dest and src in the same bank.
func copySig(opcode vm.Opcode, bank regResolver) unaryOpSig {
	return unaryOpSig{opcode: opcode, dest: bank, arg: bank}
}

func (OpIntCopy) sig() unaryOpSig { return copySig(vm.Op_IntCopy, (*assembler).intReg) }
func (OpPortionCopy) sig() unaryOpSig {
	return copySig(vm.Op_PortionCopy, (*assembler).portionReg)
}
func (OpStrCopy) sig() unaryOpSig  { return copySig(vm.Op_StrCopy, (*assembler).strReg) }
func (OpBoolCopy) sig() unaryOpSig { return copySig(vm.Op_BoolCopy, (*assembler).boolReg) }
func (OpNegInt) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_NegInt,
		dest:   (*assembler).intReg,
		arg:    (*assembler).intReg,
	}
}
func (OpIntToString) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_IntToString,
		dest:   (*assembler).strReg,
		arg:    (*assembler).intReg,
	}
}
func (OpIsZero) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_IsZero,
		dest:   (*assembler).boolReg,
		arg:    (*assembler).intReg,
	}
}
func (OpNot) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_Not,
		dest:   (*assembler).boolReg,
		arg:    (*assembler).boolReg,
	}
}
func (OpPortionToString) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_PortionToString,
		dest:   (*assembler).strReg,
		arg:    (*assembler).portionReg,
	}
}
func (OpIntToPortion) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_IntToPortion,
		dest:   (*assembler).portionReg,
		arg:    (*assembler).intReg,
	}
}
func (OpPortionToInt) sig() unaryOpSig {
	return unaryOpSig{
		opcode: vm.Op_PortionToInt,
		dest:   (*assembler).intReg,
		arg:    (*assembler).portionReg,
	}
}
func (i UnaryOp) assemble(a *assembler) error {
	sig := i.Op.sig()

	dest, err := sig.dest(a, i.Dest)
	if err != nil {
		return err
	}
	arg, err := sig.arg(a, i.Arg)
	if err != nil {
		return err
	}

	a.emit(sig.opcode, dest, arg, maxReg)
	return nil
}

type binaryOpSig struct {
	opcode vm.Opcode
	dest   regResolver
	left   regResolver
	right  regResolver
}

// comparisonSig is the shape every binary comparison shares: two operands of one
// bank, a bool dest.
func comparisonSig(opcode vm.Opcode, operand regResolver) binaryOpSig {
	return binaryOpSig{
		opcode: opcode,
		dest:   (*assembler).boolReg,
		left:   operand,
		right:  operand,
	}
}

func (OpLtInt) sig() binaryOpSig { return comparisonSig(vm.Op_LtInt, (*assembler).intReg) }
func (OpEqInt) sig() binaryOpSig { return comparisonSig(vm.Op_EqInt, (*assembler).intReg) }
func (OpLtPortion) sig() binaryOpSig {
	return comparisonSig(vm.Op_LtPortion, (*assembler).portionReg)
}
func (OpEqPortion) sig() binaryOpSig {
	return comparisonSig(vm.Op_EqPortion, (*assembler).portionReg)
}
func (OpAddInt) sig() binaryOpSig {
	return binaryOpSig{
		opcode: vm.Op_AddInt,
		dest:   (*assembler).intReg,
		left:   (*assembler).intReg,
		right:  (*assembler).intReg,
	}
}
func (OpSubInt) sig() binaryOpSig {
	return binaryOpSig{
		opcode: vm.Op_SubInt,
		dest:   (*assembler).intReg,
		left:   (*assembler).intReg,
		right:  (*assembler).intReg,
	}
}
func (OpAddString) sig() binaryOpSig {
	return binaryOpSig{
		opcode: vm.Op_AddString,
		dest:   (*assembler).strReg,
		left:   (*assembler).strReg,
		right:  (*assembler).strReg,
	}
}
func (OpStrEq) sig() binaryOpSig {
	return binaryOpSig{
		opcode: vm.Op_StrEq,
		dest:   (*assembler).boolReg,
		left:   (*assembler).strReg,
		right:  (*assembler).strReg,
	}
}

// portionArithSig is the shape of portion addition and subtraction: three
// portion operands.
func portionArithSig(opcode vm.Opcode) binaryOpSig {
	return binaryOpSig{
		opcode: opcode,
		dest:   (*assembler).portionReg,
		left:   (*assembler).portionReg,
		right:  (*assembler).portionReg,
	}
}

func (OpAddPortion) sig() binaryOpSig { return portionArithSig(vm.Op_AddPortion) }
func (OpSubPortion) sig() binaryOpSig { return portionArithSig(vm.Op_SubPortion) }
func (OpMulPortion) sig() binaryOpSig { return portionArithSig(vm.Op_MulPortion) }
func (OpMakePortion) sig() binaryOpSig {
	return binaryOpSig{
		opcode: vm.Op_MkPortion,
		dest:   (*assembler).portionReg,
		left:   (*assembler).intReg,
		right:  (*assembler).intReg,
	}
}
func (OpMonetaryToString) sig() binaryOpSig {
	return binaryOpSig{
		opcode: vm.Op_MonetaryToString,
		dest:   (*assembler).strReg,
		left:   (*assembler).strReg,
		right:  (*assembler).intReg,
	}
}

func (i BinaryOp) assemble(a *assembler) error {
	sig := i.Op.sig()

	dest, err := sig.dest(a, i.Dest)
	if err != nil {
		return err
	}
	left, err := sig.left(a, i.Left)
	if err != nil {
		return err
	}
	right, err := sig.right(a, i.Right)
	if err != nil {
		return err
	}

	a.emit(sig.opcode, dest, left, right)
	return nil
}

func (i LoadInt) assemble(a *assembler) error {
	dest, err := a.intReg(i.Dest)
	if err != nil {
		return err
	}

	poolIndex, err := a.intsPool.alloc(i.Value)
	if err != nil {
		return err
	}

	a.emitBC(vm.Op_LoadInt, dest, poolIndex)
	return nil
}

func (i LoadStr) assemble(a *assembler) error {
	dest, err := a.strReg(i.Dest)
	if err != nil {
		return err
	}

	poolIndex, err := a.stringsPool.alloc(i.Value)
	if err != nil {
		return err
	}

	a.emitBC(vm.Op_LoadStr, dest, poolIndex)
	return nil
}

func (i ConstBool) assemble(a *assembler) error {
	dest, err := a.boolReg(i.Dest)
	if err != nil {
		return err
	}

	opcode := vm.Op_ConstFalse
	if i.Value {
		opcode = vm.Op_ConstTrue
	}

	a.emit(opcode, dest, maxReg, maxReg)
	return nil
}

func (i CheckEnoughFunds) assemble(a *assembler) error {
	got, err := a.intReg(i.Got)
	if err != nil {
		return err
	}

	needed, err := a.intReg(i.Needed)
	if err != nil {
		return err
	}

	a.emit(vm.Op_CheckEnoughFunds, got, needed, maxReg)
	return nil
}

// Save needs a fourth operand (scope) but its base word's three slots are all
// taken, so it spills scope into an ext word, like PullAccount.
func (i Save) assemble(a *assembler) error {
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}
	asset, err := a.strReg(i.Asset)
	if err != nil {
		return err
	}
	amount, err := a.optionalReg((*assembler).intReg, i.Amount)
	if err != nil {
		return err
	}
	scope, err := a.optionalReg((*assembler).strReg, i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_Save, account, asset, amount)
	a.instructions = append(a.instructions, vm.Instruction{
		Opcode: maxReg,
		A:      scope,
		B:      maxReg,
		C:      maxReg,
	})
	return nil
}

func (i AssertLeftover) assemble(a *assembler) error {
	portion, err := a.portionReg(i.Portion)
	if err != nil {
		return err
	}
	var exact byte
	if i.Exact {
		exact = 1
	}
	a.emit(vm.Op_AssertLeftover, portion, exact, maxReg)
	return nil
}

func (i SetCurrentAsset) assemble(a *assembler) error {
	assetReg, err := a.strReg(i.Asset)
	if err != nil {
		return err
	}

	a.emit(vm.Op_SetCurrentAsset, assetReg, maxReg, maxReg)
	return nil
}

func (i PullAccount) assemble(a *assembler) error {
	dest, err := a.intReg(i.Dest)
	if err != nil {
		return err
	}

	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}

	cap, err := a.optionalReg((*assembler).intReg, i.Cap)
	if err != nil {
		return err
	}

	overdraft, err := a.optionalReg((*assembler).intReg, i.Overdraft)
	if err != nil {
		return err
	}

	color, err := a.optionalReg((*assembler).strReg, i.Color)
	if err != nil {
		return err
	}

	scope, err := a.optionalReg((*assembler).strReg, i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_PullAccount, dest, account, cap)

	a.instructions = append(a.instructions, vm.Instruction{
		Opcode: maxReg,    // <- UNUSED
		A:      overdraft, // overdraft (int)
		B:      color,     // color (str)
		C:      scope,     // scope (str)
	})

	return nil
}

func (i SendToAccount) assemble(a *assembler) error {
	account, err := a.optionalReg((*assembler).strReg, i.Account)
	if err != nil {
		return err
	}

	cap, err := a.optionalReg((*assembler).intReg, i.Cap)
	if err != nil {
		return err
	}

	scope, err := a.optionalReg((*assembler).strReg, i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_SendToAccount, account, cap, scope)
	return nil
}

func (i AssertSameAsset) assemble(a *assembler) error {
	left, err := a.strReg(i.Left)
	if err != nil {
		return err
	}
	right, err := a.strReg(i.Right)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertSameAsset, left, right, maxReg)

	return nil
}

func (i AssertValidAccount) assemble(a *assembler) error {
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertValidAccount, account, maxReg, maxReg)

	return nil
}

func (i AssertValidColor) assemble(a *assembler) error {
	color, err := a.strReg(i.Color)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertValidColor, color, maxReg, maxReg)

	return nil
}

func (i AssertValidScope) assemble(a *assembler) error {
	scope, err := a.strReg(i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertValidScope, scope, maxReg, maxReg)

	return nil
}

func (i AssertUnscoped) assemble(a *assembler) error {
	scope, err := a.strReg(i.Scope)
	if err != nil {
		return err
	}
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertUnscoped, scope, account, maxReg)

	return nil
}

func (i AssertNonNegativeBalance) assemble(a *assembler) error {
	balance, err := a.intReg(i.Balance)
	if err != nil {
		return err
	}
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertNonNegativeBalance, balance, account, maxReg)

	return nil
}

func (i AssertNonNegativeAmount) assemble(a *assembler) error {
	amount, err := a.intReg(i.Amount)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertNonNegativeAmount, amount, maxReg, maxReg)

	return nil
}

func (i AssertNonNegativePortion) assemble(a *assembler) error {
	portion, err := a.portionReg(i.Portion)
	if err != nil {
		return err
	}

	a.emit(vm.Op_AssertNonNegativePortion, portion, maxReg, maxReg)

	return nil
}

func (i SetTxMeta) assemble(a *assembler) error {
	key, err := a.strReg(i.Key)
	if err != nil {
		return err
	}
	value, err := a.strReg(i.Value)
	if err != nil {
		return err
	}

	a.emit(vm.Op_SetTxMeta, key, value, maxReg)

	return nil
}

// emitMeta emits the shared base word for a meta(account, key) read (dest,
// account, key) plus an ext word carrying scope, shared by MetaStr/Int/Portion.
// MetaMonetary needs its ext word for a second destination too, so it builds its
// own instead of sharing this helper.
func (a *assembler) emitMeta(opcode vm.Opcode, dest byte, account, key Reg, scope *Reg) error {
	acc, err := a.strReg(account)
	if err != nil {
		return err
	}
	k, err := a.strReg(key)
	if err != nil {
		return err
	}
	s, err := a.optionalReg((*assembler).strReg, scope)
	if err != nil {
		return err
	}

	a.emit(opcode, dest, acc, k)
	a.instructions = append(a.instructions, vm.Instruction{
		Opcode: maxReg,
		A:      s,
		B:      maxReg,
		C:      maxReg,
	})
	return nil
}

func (MetaStr) assembleMeta(a *assembler, dest, account, key Reg, scope *Reg) error {
	d, err := a.strReg(dest)
	if err != nil {
		return err
	}
	return a.emitMeta(vm.Op_MetaStr, d, account, key, scope)
}

func (MetaInt) assembleMeta(a *assembler, dest, account, key Reg, scope *Reg) error {
	d, err := a.intReg(dest)
	if err != nil {
		return err
	}
	return a.emitMeta(vm.Op_MetaInt, d, account, key, scope)
}

func (MetaPortion) assembleMeta(a *assembler, dest, account, key Reg, scope *Reg) error {
	d, err := a.portionReg(dest)
	if err != nil {
		return err
	}
	return a.emitMeta(vm.Op_MetaPortion, d, account, key, scope)
}

func (i MetaVar) assemble(a *assembler) error {
	return i.Typ.assembleMeta(a, i.Dest, i.Account, i.Key, i.Scope)
}

// MetaMonetary needs four operands plus scope, so it spills the second
// destination and scope into its own ext word rather than sharing emitMeta
// (which would otherwise burn a second, conflicting ext word).
func (i MetaMonetary) assemble(a *assembler) error {
	destAsset, err := a.strReg(i.DestAsset)
	if err != nil {
		return err
	}
	destAmount, err := a.intReg(i.DestAmount)
	if err != nil {
		return err
	}
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}
	key, err := a.strReg(i.Key)
	if err != nil {
		return err
	}
	scope, err := a.optionalReg((*assembler).strReg, i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_MetaMonetary, destAsset, account, key)
	a.instructions = append(a.instructions, vm.Instruction{
		Opcode: maxReg,
		A:      destAmount,
		B:      scope,
		C:      maxReg,
	})
	return nil
}

// SetAccountMeta needs a fourth operand (scope) but its base word's three slots
// are all taken, so it spills scope into an ext word, like Save.
func (i SetAccountMeta) assemble(a *assembler) error {
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}
	key, err := a.strReg(i.Key)
	if err != nil {
		return err
	}
	value, err := a.strReg(i.Value)
	if err != nil {
		return err
	}
	scope, err := a.optionalReg((*assembler).strReg, i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_SetAccountMeta, account, key, value)
	a.instructions = append(a.instructions, vm.Instruction{
		Opcode: maxReg,
		A:      scope,
		B:      maxReg,
		C:      maxReg,
	})

	return nil
}

// FetchBalance needs a fourth operand (scope) but its base word's three slots
// are all taken, so it spills scope into an ext word, like Save.
func (i FetchBalance) assemble(a *assembler) error {
	dest, err := a.intReg(i.Dest)
	if err != nil {
		return err
	}
	account, err := a.strReg(i.Account)
	if err != nil {
		return err
	}
	asset, err := a.strReg(i.Asset)
	if err != nil {
		return err
	}
	scope, err := a.optionalReg((*assembler).strReg, i.Scope)
	if err != nil {
		return err
	}

	a.emit(vm.Op_Balance, dest, account, asset)
	a.instructions = append(a.instructions, vm.Instruction{
		Opcode: maxReg,
		A:      scope,
		B:      maxReg,
		C:      maxReg,
	})

	return nil
}

// assembleCondJmp emits either conditional jump: they differ only in the opcode.
func (a *assembler) assembleCondJmp(opcode vm.Opcode, cond Reg, target Label) error {
	condReg, err := a.boolReg(cond)
	if err != nil {
		return err
	}

	a.patches = append(a.patches, patch{
		Label: target,
		index: len(a.instructions),
		getInstruction: func(delta uint16) vm.Instruction {
			return vm.NewBC(opcode, condReg, delta)
		},
	})

	// Emit dummy instruction
	a.emit(0, 0, 0, 0)

	return nil
}

func (i JmpIfFalse) assemble(a *assembler) error {
	return a.assembleCondJmp(vm.Op_JmpIfFalse, i.Cond, i.Target)
}

func (i JmpIfTrue) assemble(a *assembler) error {
	return a.assembleCondJmp(vm.Op_JmpIfTrue, i.Cond, i.Target)
}

func (i Jmp) assemble(a *assembler) error {
	a.patches = append(a.patches, patch{
		Label: i.Target,
		index: len(a.instructions),
		getInstruction: func(delta uint16) vm.Instruction {
			return vm.NewBC(vm.Op_Jmp, 0, delta)
		},
	})

	// Emit dummy instruction
	a.emit(0, 0, 0, 0)

	return nil
}

func (VarInt) assembleLoad(a *assembler, dest Reg, index uint16) error {
	return a.loadVar(&a.ints, vm.Op_LoadVarInt, dest, index)
}

func (VarStr) assembleLoad(a *assembler, dest Reg, index uint16) error {
	return a.loadVar(&a.strings, vm.Op_LoadVarStr, dest, index)
}

func (a *assembler) loadVar(bank *regPool, op vm.Opcode, dest Reg, index uint16) error {
	if bank.scanning && bank.inputs != nil {
		// Only a first definition can be the sole definition.
		if _, seen := bank.lastUse[dest]; !seen {
			bank.inputs[dest] = inputLoad{pos: bank.curPos, op: op, index: index}
		}
	} else if bank.next == maxReg && len(bank.freeList) == 0 {
		// A new input can wait for its first use instead of displacing
		// another value just to hold it across the rest of the prologue.
		if _, ok := bank.inputs[dest]; ok {
			return nil
		}
	}
	d, err := bank.index(a, dest)
	if err != nil {
		return err
	}
	a.emitBC(op, d, index)
	return nil
}

func (i LoadVar) assemble(a *assembler) error {
	if i.Index < 0 || i.Index > math.MaxUint16 {
		return fmt.Errorf("%w: %s index %d outside 0..%d", ErrVariablePoolOverflow, i.Typ, i.Index, math.MaxUint16)
	}
	return i.Typ.assembleLoad(a, i.Dest, uint16(i.Index))
}

func (i LabelMarker) assemble(a *assembler) error {
	if _, ok := a.labels[i.Label]; ok {
		return fmt.Errorf("duplicate label declaration of `%s`", string(i.Label))
	}
	a.labels[i.Label] = len(a.instructions)

	return nil
}

// the mark ops take no register, so there is nothing to allocate and no way to
// fail here

func (i MarkPush) assemble(a *assembler) error {
	a.emit(vm.Op_MarkPush, maxReg, maxReg, maxReg)
	return nil
}

func (i MarkEnd) assemble(a *assembler) error {
	var rewind byte
	if i.Rewind {
		rewind = 1
	}
	a.emit(vm.Op_MarkEnd, rewind, maxReg, maxReg)
	return nil
}
