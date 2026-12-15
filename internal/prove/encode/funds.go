package encode

import (
	"fmt"
	"sort"

	"github.com/formancehq/numscript/internal/ir"
	"github.com/formancehq/numscript/internal/prove/smt"
)

func (e *encoder) pull(pos int, in ir.PullAccount) error {
	accts, err := e.operand(pos, in.Account)
	if err != nil {
		return err
	}
	asset, err := e.currentAsset(pos)
	if err != nil {
		return err
	}
	cap, err := e.optTerm(pos, in.Cap)
	if err != nil {
		return err
	}
	overdraft, err := e.optTerm(pos, in.Overdraft)
	if err != nil {
		return err
	}
	if cap == nil && overdraft == nil {
		e.comment(pos)
		e.fail(pos, UncappedSource, smt.Bool(true))
		return nil
	}

	e.comment(pos)
	var out smt.Term
	switch overdraft {
	case nil:
		// unbounded: the balance is never read
		out = smt.Max0(cap)
	default:
		bal := e.readBalance(accts, asset)
		available := e.def(fmt.Sprintf("available@%d", pos), smt.Max0(smt.Add(bal, smt.Max0(overdraft))))
		if cap == nil {
			out = available
		} else {
			out = smt.Ite(smt.Lt(cap, available), smt.Max0(cap), available)
		}
	}
	for _, a := range accts {
		e.touch(Key{a.name, asset})
	}
	e.setInt(pos, in.Dest, out)
	out = e.cur.regs[in.Dest].t
	e.cur.slots[pos] = &slot{pos: pos, accts: accts, amount: out}
	for _, a := range accts {
		k := Key{a.name, asset}
		bal := e.balanceOf(e.cur, k)
		e.cur.bal[k] = e.def(fmt.Sprintf("bal(%s)@%d", k, pos), smt.Ite(a.g, smt.Sub(bal, out), bal))
	}
	return nil
}

func (e *encoder) send(pos int, in ir.SendToAccount) error {
	asset, err := e.currentAsset(pos)
	if err != nil {
		return err
	}
	var dests []acct
	if in.Account != nil {
		dests, err = e.operand(pos, *in.Account)
		if err != nil {
			return err
		}
		for _, d := range dests {
			e.touch(Key{d.name, asset})
		}
	}
	rem, err := e.optTerm(pos, in.Cap)
	if err != nil {
		return err
	}

	e.comment(pos)
	zero := smt.Int64(0)
	sentAdd := map[Key]smt.Term{}
	refundAdd := map[Key]smt.Term{}
	movedAdd := map[MoveKey]smt.Term{}
	var received = zero
	for _, sl := range e.cur.sortedSlots() {
		if n, ok := smt.AsInt(sl.amount); ok && n.Sign() == 0 {
			continue
		}
		var take smt.Term
		if rem == nil {
			take = sl.amount
			sl.amount = zero
		} else {
			take = e.def(fmt.Sprintf("take#%d@%d", sl.pos, pos), smt.Ite(smt.Lt(zero, rem), smt.Min(sl.amount, rem), zero))
			rem = e.def(fmt.Sprintf("rem#%d@%d", sl.pos, pos), smt.Sub(rem, take))
			sl.amount = e.def(fmt.Sprintf("slot#%d@%d", sl.pos, pos), smt.Sub(sl.amount, take))
		}
		// the take leaves whichever account the slot was pulled from
		for _, a := range sl.accts {
			src := Key{a.name, asset}
			part := smt.Ite(a.g, take, zero)
			if in.Account == nil {
				refundAdd[src] = smt.Add(orZero(refundAdd[src]), part)
				continue
			}
			e.touch(src)
			sentAdd[src] = smt.Add(orZero(sentAdd[src]), part)
			for _, d := range dests {
				if !compatible(a, d) {
					continue
				}
				m := MoveKey{a.name, d.name, asset}
				e.moves[m] = struct{}{}
				movedAdd[m] = smt.Add(orZero(movedAdd[m]), smt.Ite(smt.And(a.g, d.g), take, zero))
			}
		}
		if in.Account != nil {
			received = smt.Add(received, take)
		}
	}

	rset := map[Key]struct{}{}
	for k := range refundAdd {
		rset[k] = struct{}{}
	}
	for _, k := range sortedKeys(rset) {
		e.cur.bal[k] = e.def(fmt.Sprintf("bal(%s)@%d", k, pos), smt.Add(e.balanceOf(e.cur, k), refundAdd[k]))
	}
	set := map[Key]struct{}{}
	for k := range sentAdd {
		set[k] = struct{}{}
	}
	for _, k := range sortedKeys(set) {
		e.cur.sent[k] = e.def(fmt.Sprintf("sent(%s)@%d", k, pos), smt.Add(orZero(e.cur.sent[k]), sentAdd[k]))
	}
	mset := map[MoveKey]struct{}{}
	for m := range movedAdd {
		mset[m] = struct{}{}
	}
	for _, m := range sortedMoveKeys(mset) {
		e.cur.moved[m] = e.def(fmt.Sprintf("moved(%s)@%d", m, pos), smt.Add(orZero(e.cur.moved[m]), movedAdd[m]))
	}
	for _, d := range dests {
		dk := Key{d.name, asset}
		got := smt.Ite(d.g, received, zero)
		e.cur.recv[dk] = e.def(fmt.Sprintf("received(%s)@%d", dk, pos), smt.Add(orZero(e.cur.recv[dk]), got))
		e.cur.bal[dk] = e.def(fmt.Sprintf("bal(%s)@%d", dk, pos), smt.Add(e.balanceOf(e.cur, dk), got))
	}
	return nil
}

func (e *encoder) save(pos int, in ir.Save) error {
	accts, err := e.operand(pos, in.Account)
	if err != nil {
		return err
	}
	asset, err := e.str(pos, in.Asset)
	if err != nil {
		return err
	}
	amount, err := e.optTerm(pos, in.Amount)
	if err != nil {
		return err
	}
	e.comment(pos)
	for _, a := range accts {
		k := Key{a.name, asset}
		bal := e.balanceOf(e.cur, k)
		e.touch(k)
		var saved smt.Term
		if amount == nil {
			saved = smt.Min(bal, smt.Int64(0))
		} else {
			// a balance with no positive funds is left as it is: saving
			// never forgives a debt
			saved = smt.Ite(smt.Le(bal, smt.Int64(0)), bal, smt.Max0(smt.Sub(bal, amount)))
		}
		e.cur.bal[k] = e.def(fmt.Sprintf("bal(%s)@%d", k, pos), smt.Ite(a.g, saved, bal))
	}
	return nil
}

func (e *encoder) fetchBalance(pos int, in ir.FetchBalance) error {
	accts, err := e.operand(pos, in.Account)
	if err != nil {
		return err
	}
	asset, err := e.str(pos, in.Asset)
	if err != nil {
		return err
	}
	for _, a := range accts {
		e.touch(Key{a.name, asset})
	}
	e.setInt(pos, in.Dest, e.readBalance(accts, asset))
	return nil
}

func (e *encoder) markEnd(pos int, in ir.MarkEnd) error {
	if len(e.cur.marks) == 0 {
		return fmt.Errorf("encode: instruction %d: mark end with no open mark", pos)
	}
	f := e.cur.marks[len(e.cur.marks)-1]
	e.cur.marks = e.cur.marks[:len(e.cur.marks)-1]
	if !in.Rewind {
		return nil
	}
	asset, err := e.currentAsset(pos)
	if err != nil {
		return err
	}
	e.comment(pos)
	for _, sl := range e.cur.sortedSlots() {
		if n, ok := smt.AsInt(sl.amount); ok && n.Sign() == 0 {
			continue
		}
		// the slot is repaid when the region was opened before its pull
		cands := make([]int, 0, len(f))
		for c := range f {
			if c < sl.pos {
				cands = append(cands, c)
			}
		}
		sort.Ints(cands)
		guards := make([]smt.Term, len(cands))
		for i, c := range cands {
			guards[i] = f[c]
		}
		repay := smt.Or(guards...)
		if smt.IsFalse(repay) {
			continue
		}
		for _, a := range sl.accts {
			k := Key{a.name, asset}
			e.cur.bal[k] = e.def(fmt.Sprintf("bal(%s)#%d@%d", k, sl.pos, pos), smt.Add(e.balanceOf(e.cur, k), smt.Ite(smt.And(repay, a.g), sl.amount, smt.Int64(0))))
		}
		sl.amount = e.def(fmt.Sprintf("slot#%d@%d", sl.pos, pos), smt.Ite(repay, smt.Int64(0), sl.amount))
	}
	return nil
}
