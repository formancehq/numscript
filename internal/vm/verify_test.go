package vm

import (
	"math/big"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func mustReject(t *testing.T, p Program) {
	t.Helper()
	require.Error(t, Verify(fullBanks(p)))
}

func mustAccept(t *testing.T, p Program) {
	t.Helper()
	require.NoError(t, Verify(fullBanks(p)))
}

func TestVerifyUnknownOpcode(t *testing.T) {
	mustReject(t, Program{Instructions: []Instruction{abc(0xFE, 0, 0, 0)}})
}

func TestVerifyTruncatedMultiWord(t *testing.T) {
	// each of these needs an ext word the stream doesn't have
	for _, op := range []Opcode{
		Op_PullAccount,
		Op_Save,
		Op_SetAccountMeta,
		Op_MetaStr,
		Op_MetaInt,
		Op_MetaPortion,
		Op_MetaMonetary,
		Op_Balance,
	} {
		mustReject(t, Program{
			Instructions: []Instruction{bc(Op_LoadStr, 0, 0), abc(op, 0, 0, 0)},
			StringsPool:  []string{"acc"},
		})
	}
}

func TestVerifyConstIndexOutOfRange(t *testing.T) {
	mustReject(t, Program{Instructions: []Instruction{bc(Op_LoadInt, 0, 3)}})
	mustReject(t, Program{Instructions: []Instruction{bc(Op_LoadStr, 0, 3)}})
}

func TestVerifyJumpPastEndIsFine(t *testing.T) {
	// pc runs off the end and the loop stops; nothing to guard
	mustAccept(t, Program{Instructions: []Instruction{
		abc(Op_ConstTrue, 0, nilReg, nilReg),
		bc(Op_JmpIfTrue, 0, 99),
	}})
}

func TestVerifyJumpIntoExtWord(t *testing.T) {
	// instruction 2 is Op_Balance's ext word, not an instruction boundary
	mustReject(t, Program{
		Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg),
			bc(Op_JmpIfTrue, 0, 1),
			abc(Op_Balance, 0, 0, 0),
			abc(0, nilReg, nilReg, nilReg), // ext
		},
		StringsPool: []string{"acc"},
	})
}

func TestVerifyStreamingJumps(t *testing.T) {
	jump := func(delta uint16) Instruction { return bc(Op_Jmp, 0, delta) }
	save := abc(Op_Save, 0, 1, nilReg)
	ext := abc(0xFE, nilReg, nilReg, nilReg) // ignored opcode
	badPool := bc(Op_LoadStr, 0, 0)
	read := abc(Op_Not, 0, 1, nilReg)

	for _, tc := range []struct {
		name string
		code []Instruction
		want string
	}{
		{"unreachable jump still needs a boundary", []Instruction{jump(3), jump(1), save, ext}, "at instruction 1: jump to 3 lands inside an instruction"},
		{"first source wins for shared target", []Instruction{jump(2), jump(1), save, ext}, "at instruction 0: jump to 3 lands inside an instruction"},
		{"first source wins across targets", []Instruction{jump(4), jump(1), save, ext, save, ext}, "at instruction 0: jump to 5 lands inside an instruction"},
		{"earlier jump beats pool error", []Instruction{jump(2), badPool, save, ext}, "at instruction 0: jump to 3 lands inside an instruction"},
		{"earlier pool error beats jump", []Instruction{badPool, jump(1), save, ext}, "at instruction 0: string constant 0 out of range"},
		{"jump beats unassigned read", []Instruction{read, jump(1), save, ext}, "at instruction 1: jump to 3 lands inside an instruction"},
		{"decode error beats jump", []Instruction{jump(1), save, ext, save}, "truncated instruction at 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireRejectedWith(t, Program{Instructions: tc.code}, tc.want)
		})
	}

	t.Run("unreachable jump cannot make its target reachable", func(t *testing.T) {
		mustAccept(t, Program{Instructions: []Instruction{jump(2), jump(0), read}})
	})

	t.Run("unreachable loads still require variables", func(t *testing.T) {
		p := fullBanks(Program{Instructions: []Instruction{jump(1), bc(Op_LoadVarInt, 0, 3)}})
		_, err := VerifyWithVars(p, &Vars{})
		require.ErrorContains(t, err, "program reads int var 3")
	})
}

func TestVerifyReadNotAssignedOnAllPaths(t *testing.T) {
	// int reg 1 is written only on the fall-through path, then read at the join
	mustReject(t, Program{
		Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg), // 0: b0 = true
			bc(Op_JmpIfTrue, 0, 1),               // 1: skip instruction 2
			bc(Op_LoadInt, 1, 0),                 // 2: i1 = 0   (skipped when jumping)
			abc(Op_NegInt, 2, 1, nilReg),         // 3: i2 = -i1 (i1 maybe unassigned)
		},
		IntsPool: []big.Int{*big.NewInt(0)},
	})
}

func TestVerifyAssignedOnBothBranchesIsFine(t *testing.T) {
	// the same register written on either side of a diamond is assigned at the join
	mustAccept(t, Program{
		Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg), // 0: b0 = true
			bc(Op_JmpIfTrue, 0, 2),               // 1: -> 4
			bc(Op_LoadInt, 1, 0),                 // 2: i1 = 0
			bc(Op_Jmp, 0, 1),                     // 3: -> 5
			bc(Op_LoadInt, 1, 0),                 // 4: i1 = 0
			abc(Op_NegInt, 2, 1, nilReg),         // 5: i2 = -i1
		},
		IntsPool: []big.Int{*big.NewInt(0)},
	})
}

func TestVerifyPendingJumpTargets(t *testing.T) {
	write0 := abc(Op_ConstTrue, 0, nilReg, nilReg)
	write1 := abc(Op_ConstTrue, 1, nilReg, nilReg)
	read1 := abc(Op_BoolCopy, 0, 1, nilReg)
	jump := func(delta uint16) Instruction { return bc(Op_Jmp, 0, delta) }
	branch := func(delta uint16) Instruction { return bc(Op_JmpIfTrue, 0, delta) }
	for _, c := range []struct {
		name    string
		instrs  []Instruction
		wantErr string
	}{
		{"first jump skips write", []Instruction{write0, branch(2), write1, jump(0), read1}, "at instruction 4:"},
		{"second jump skips write", []Instruction{write0, branch(2), write1, jump(1), jump(0), read1}, "at instruction 5:"},
		{"both jumps preserve write", []Instruction{write0, write1, branch(2), jump(1), read1, read1}, ""},
		{"jump skips invalid read", []Instruction{write0, jump(1), read1, write1, read1}, ""},
		{"crossing targets", []Instruction{write0, branch(2), write1, branch(2), write1, jump(0), read1}, ""},
		{"crossing targets must preserve older snapshot", []Instruction{write0, branch(2), write1, branch(2), read1, write1, read1}, "at instruction 4:"},
		{"later target restores its own state", []Instruction{write0, branch(2), write1, branch(2), jump(2), read1, read1}, ""},
		{"conditional exit keeps fallthrough", []Instruction{write0, branch(65535), read1}, "at instruction 2:"},
		{"unconditional exit stops fallthrough", []Instruction{write0, jump(65535), read1}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Program{Instructions: c.instrs}
			if c.wantErr == "" {
				mustAccept(t, p)
			} else {
				requireRejectedWith(t, p, c.wantErr+" bool register 1 read before being assigned")
			}
		})
	}
}

// A type confusion at the bytecode level shows up as a read of a register that
// was never written: the bank is part of a register's identity, so string 0 and
// int 0 are different registers.
func TestVerifyTypeConfusionIsAnUnassignedRead(t *testing.T) {
	mustReject(t, Program{
		Instructions: []Instruction{
			bc(Op_LoadStr, 0, 0),         // strings[0] = "x"
			abc(Op_NegInt, 1, 0, nilReg), // reads ints[0], never written
		},
		StringsPool: []string{"x"},
	})
}

func TestVerifyCurrentAssetNotSet(t *testing.T) {
	mustReject(t, Program{
		Instructions: []Instruction{
			bc(Op_LoadStr, 0, 0),
			abc(Op_SendToAccount, 0, nilReg, nilReg),
		},
		StringsPool: []string{"dest"},
	})
}

func TestVerifyRegisterBeyondDeclaredMax(t *testing.T) {
	p := Program{
		Instructions: []Instruction{bc(Op_LoadInt, 5, 0)},
		IntsPool:     []big.Int{*big.NewInt(1)},
	}

	p.MaxRegInt = 5 // registers 0..4, so 5 is out
	require.Error(t, Verify(p))

	p.MaxRegInt = 6
	require.NoError(t, Verify(p))
}

func TestVerifyNilRegInNonOptionalOperand(t *testing.T) {
	// Op_SetCurrentAsset always dereferences A, so nilReg there is malformed
	mustReject(t, Program{Instructions: []Instruction{
		abc(Op_SetCurrentAsset, nilReg, nilReg, nilReg),
	}})
}

func TestVerifyNilRegInOptionalOperandIsFine(t *testing.T) {
	// Op_Save's amount is optional: nilReg means "save all"
	mustAccept(t, Program{
		Instructions: []Instruction{
			bc(Op_LoadStr, 0, 0),
			bc(Op_LoadStr, 1, 1),
			abc(Op_Save, 0, 1, nilReg),
			abc(0, nilReg, nilReg, nilReg), // ext: no scope
		},
		StringsPool: []string{"acc", "USD/2"},
	})
}

func TestVerifyFlagOperand(t *testing.T) {
	// Exec tests `instr.A == 1`, so a 2 would silently commit a region meant to
	// rewind
	mustReject(t, Program{Instructions: []Instruction{
		abc(Op_MarkPush, nilReg, nilReg, nilReg),
		abc(Op_MarkEnd, 2, nilReg, nilReg),
	}})
	mustAccept(t, Program{Instructions: []Instruction{
		abc(Op_MarkPush, nilReg, nilReg, nilReg),
		abc(Op_MarkEnd, 1, nilReg, nilReg),
	}})
}

func requireRejectedWith(t *testing.T, p Program, msg string) {
	t.Helper()
	require.ErrorContains(t, Verify(fullBanks(p)), msg)
}

func TestVerifyMarkBalance(t *testing.T) {
	push := abc(Op_MarkPush, nilReg, nilReg, nilReg)
	commit := abc(Op_MarkEnd, 0, nilReg, nilReg)
	rewind := abc(Op_MarkEnd, 1, nilReg, nilReg)

	t.Run("end with no open mark", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{commit}}, "mark end with no open mark")
		requireRejectedWith(t, Program{Instructions: []Instruction{push, rewind, commit}}, "mark end with no open mark")
	})

	t.Run("mark open at the end", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{push}}, "end with 1 open marks")
	})

	t.Run("mark open when jumping past the end", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg), // 0
			push,                                 // 1
			bc(Op_JmpIfTrue, 0, 1),               // 2: -> 4, past the end
			commit,                               // 3
		}}, "end with 1 open marks")
	})

	t.Run("paths join with different depths", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg), // 0
			bc(Op_JmpIfTrue, 0, 1),               // 1: -> 3, skipping the push
			push,                                 // 2
			commit,                               // 3
		}}, "different numbers of open marks")
	})

	t.Run("shared target reports the first conflicting depths", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg),
			bc(Op_JmpIfTrue, 0, 4), // -> 6 at depth 0
			push,
			bc(Op_JmpIfTrue, 0, 2), // -> 6 at depth 1
			push,
			bc(Op_Jmp, 0, 0), // -> 6 at depth 2
			commit,
		}}, "at instruction 6: paths join with different numbers of open marks (0 and 1)")
	})

	t.Run("earlier mark error precedes a pending conflict", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg),
			bc(Op_JmpIfTrue, 0, 4), // -> 6 at depth 0
			push,
			bc(Op_JmpIfTrue, 0, 2), // -> 6 at depth 1
			commit,
			commit, // underflow before reaching the join
			push,
		}}, "at instruction 5: mark end with no open mark")
	})

	t.Run("assignment error takes priority over an earlier mark error", func(t *testing.T) {
		requireRejectedWith(t, Program{Instructions: []Instruction{
			commit,
			abc(Op_BoolCopy, 0, 1, nilReg),
		}}, "at instruction 1: bool register 1 read before being assigned")
	})

	t.Run("jump restores depth after a different path exits", func(t *testing.T) {
		mustAccept(t, Program{Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg),
			push,
			bc(Op_JmpIfTrue, 0, 2), // -> 5 with one open mark
			rewind,
			bc(Op_Jmp, 0, 1), // exit with no open marks
			commit,
		}})
	})

	// the oneof shape: a branch that covers the amount jumps out with its mark
	// still open, and the commit after the join closes it
	t.Run("oneof shape is fine", func(t *testing.T) {
		mustAccept(t, Program{Instructions: []Instruction{
			abc(Op_ConstTrue, 0, nilReg, nilReg), // 0
			push,                                 // 1
			bc(Op_JmpIfTrue, 0, 2),               // 2: -> 5
			rewind,                               // 3
			push,                                 // 4
			commit,                               // 5
		}})
	})

	t.Run("unreachable mark end is ignored", func(t *testing.T) {
		mustAccept(t, Program{Instructions: []Instruction{
			bc(Op_Jmp, 0, 1), // 0: -> 2
			commit,           // 1
		}})
	})
}

func TestVerifyWithVars(t *testing.T) {
	p := fullBanks(Program{Instructions: []Instruction{
		bc(Op_LoadVarInt, 0, 1), // reads int var 1, so 2 are needed
	}})

	require.NoError(t, Verify(p), "Verify alone says nothing about vars")

	_, err := VerifyWithVars(p, nil)
	require.Error(t, err)

	_, err = VerifyWithVars(p, &Vars{IntsPool: []big.Int{*big.NewInt(0)}})
	require.Error(t, err)

	info, err := VerifyWithVars(p, &Vars{IntsPool: []big.Int{*big.NewInt(0), *big.NewInt(1)}})
	require.NoError(t, err)
	require.True(t, info.CheckVars(&Vars{IntsPool: []big.Int{*big.NewInt(0), *big.NewInt(1)}}),
		"the exact vars just verified must be reported sufficient")
	require.True(t, info.CheckVars(&Vars{IntsPool: []big.Int{*big.NewInt(0), *big.NewInt(1), *big.NewInt(2)}}),
		"a larger pool still satisfies the same requirement")
	require.False(t, info.CheckVars(&Vars{IntsPool: []big.Int{*big.NewInt(0)}}),
		"a smaller pool no longer satisfies the requirement")
	require.False(t, info.CheckVars(nil),
		"nil is only sufficient when the program reads no vars")
}

func TestVerifyWithVarsAllowsNilWhenNoneAreRead(t *testing.T) {
	info, err := VerifyWithVars(fullBanks(Program{
		Instructions: []Instruction{bc(Op_LoadInt, 0, 0)},
		IntsPool:     []big.Int{*big.NewInt(1)},
	}), nil)
	require.NoError(t, err)
	require.True(t, info.CheckVars(nil))
}

func TestVerifyEmptyProgram(t *testing.T) {
	mustAccept(t, Program{})
}

func TestVerifyPullDestAliasesCapOrOverdraft(t *testing.T) {
	pull := func(dest, cap, overdraft byte) Program {
		return Program{
			Instructions: []Instruction{
				bc(Op_LoadStr, 0, 0),
				bc(Op_LoadInt, 0, 0),
				bc(Op_LoadInt, 1, 0),
				abc(Op_SetCurrentAsset, 0, nilReg, nilReg),
				abc(Op_PullAccount, dest, 0, cap),
				abc(0, overdraft, nilReg, nilReg), // ext
			},
			StringsPool: []string{"acc"},
			IntsPool:    []big.Int{*big.NewInt(1)},
		}
	}
	requireRejectedWith(t, pull(0, 0, 1), "aliases its cap or overdraft")
	requireRejectedWith(t, pull(1, 0, 1), "aliases its cap or overdraft")
	mustAccept(t, pull(2, 0, 1))
	// the two bounds are read-only, so they may share a register
	mustAccept(t, pull(2, 0, 0))
}

// Every valid bank/index pair must set a distinct bit. This covers the
// boundaries between words as well as the current-asset pseudo-register.
func TestAssignedSetDistinctRegisters(t *testing.T) {
	p := fullBanks(Program{})
	var assigned assignedSet
	for bank := bankInt; bank <= bankCurrentAsset; bank++ {
		for i := range p.maxReg(bank) {
			r := regRef{bank, i}
			require.False(t, assigned.contains(r), "already assigned %v", r)
			assigned.add(r)
			require.True(t, assigned.contains(r), "missing %v", r)
		}
	}
}

func TestVerifyCurrentAssetAtJoin(t *testing.T) {
	// All four physical banks have their highest register assigned.
	// The branch can still skip the write to the current asset.
	const last = 254
	p := Program{Instructions: []Instruction{
		bc(Op_LoadVarInt, last, 0),
		bc(Op_LoadVarStr, last, 0),
		abc(Op_IntToPortion, last, last, nilReg),
		abc(Op_ConstTrue, last, nilReg, nilReg),
		bc(Op_JmpIfTrue, last, 1),
		abc(Op_SetCurrentAsset, last, nilReg, nilReg),
		abc(Op_SendToAccount, last, nilReg, nilReg),
	}}
	requireRejectedWith(t, p, "current asset read before being assigned on all paths")
	p.Instructions[4] = bc(Op_JmpIfTrue, last, 0)
	mustAccept(t, p)
}

// Keep all inputs live until the second half of the program.
func BenchmarkVerifyRegisters(b *testing.B) {
	for _, n := range []int{1, 8, 255} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			p := Program{MaxRegInt: byte(n)}
			for i := range n {
				p.Instructions = append(p.Instructions, bc(Op_LoadVarInt, byte(i), uint16(i)))
			}
			for i := range n {
				p.Instructions = append(p.Instructions, abc(Op_AssertNonNegativeAmount, byte(i), nilReg, nilReg))
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := Verify(p); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
