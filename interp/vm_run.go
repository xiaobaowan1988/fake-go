package interp

import (
	"fmt"
	"unicode/utf8"

	"github.com/xiaobaowan1988/fake-go/token"
	"github.com/xiaobaowan1988/fake-go/types"
)

// iter is the state of a range loop.
type iter struct {
	kind   int // 0 slice, 1 array, 2 string, 3 map, 4 int, 5 channel
	slice  Slice
	arr    *ArrayVal
	str    string
	m      *MapVal
	ents   []mapEnt
	i, n   int
	want   bool // the value is used (copy aggregates)
	et, kt types.Type
	unsign bool
	ch     *Chan
	in     *Interp
}

func newIter(x Value, xt types.Type, want bool, in *Interp) *iter {
	it := &iter{want: want, in: in}
	switch u := under(xt).(type) {
	case *types.Chan:
		it.kind, it.ch = 5, asChan(x)
	case *types.Slice:
		it.kind, it.slice, it.et = 0, x.(Slice), u.Elem()
		it.n = it.slice.len
	case *types.Array:
		it.kind, it.et = 1, u.Elem()
		it.arr = x.(*ArrayVal)
		if want {
			it.arr = copyAs(it.arr, xt).(*ArrayVal) // the range expression is evaluated once
		}
		it.n = len(it.arr.Elems)
	case *types.Pointer:
		it.kind = 1
		av, _ := x.(*ArrayVal)
		if av == nil {
			in.nilDeref()
		}
		it.arr, it.et = av, under(u.Elem()).(*types.Array).Elem()
		it.n = len(av.Elems)
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			it.kind, it.str = 2, x.(string)
			it.n = len(it.str)
		} else {
			it.kind, it.n = 4, int(toInt(x))
			it.unsign = u.Info()&types.IsUnsigned != 0
		}
	case *types.Map:
		it.kind, it.kt, it.et = 3, u.Key(), u.Elem()
		it.m, _ = x.(*MapVal)
		it.ents = it.m.entries()
	}
	return it
}

func (it *iter) next() (k, v Value, ok bool) {
	switch it.kind {
	case 0:
		if it.i >= it.n {
			return
		}
		if it.want {
			v = copyAs(it.slice.base.elems[it.slice.off+it.i], it.et)
		}
		k = int64(it.i)
	case 1:
		if it.i >= it.n {
			return
		}
		if it.want {
			v = copyAs(it.arr.Elems[it.i], it.et)
		}
		k = int64(it.i)
	case 2:
		if it.i >= it.n {
			return
		}
		r, size := utf8.DecodeRuneInString(it.str[it.i:])
		k, v = int64(it.i), int64(r)
		it.i += size
		return k, v, true
	case 3:
		for it.i < len(it.ents) {
			e := it.ents[it.i]
			it.i++
			cur, live := it.m.get(e.key)
			if !live { // deleted during iteration
				continue
			}
			return e.key, copyAs(cur, it.et), true
		}
		return
	case 5:
		k, ok = it.in.chanRecv(it.ch)
		return k, nil, ok
	case 4:
		if it.i >= it.n {
			return
		}
		if it.unsign {
			k = uint64(it.i)
		} else {
			k = int64(it.i)
		}
	}
	it.i++
	return k, v, true
}

// runVM runs compiled code for closure c. Arguments (and the receiver)
// become the first local slots; dp is the frame whose deferred call this is
// (for recover). Functions with defer statements get a Frame that collects
// the deferred calls and the panic state, as in the tree walker.
func (in *Interp) runVM(f *vmFunc, c *Closure, recv Value, hasRecv bool, args []Value, dp *Frame) []Value {
	locals := make([]Value, f.nlocals)
	if hasRecv {
		locals[0] = recv
		copy(locals[1:], args)
	} else {
		copy(locals, args)
	}
	for i, sl := range f.resSlots {
		locals[sl] = zeroValue(f.resTypes[i])
	}
	if !f.hasDefer {
		return in.vmLoop(f, locals, c.caps, dp, nil)
	}
	fr := &Frame{deferParent: dp}
	var res []Value
	func() {
		defer func() {
			if in.dying {
				return
			}
			if r := recover(); r != nil {
				fr.panic = in.asPanic(r)
			}
		}()
		res = in.vmLoop(f, locals, c.caps, dp, fr)
	}()
	in.runDefers(fr)
	if fr.panic != nil {
		panic(fr.panic)
	}
	switch {
	case len(f.allResults) == 0:
		return nil
	case f.named:
		out := make([]Value, len(f.resSlots))
		for i, sl := range f.resSlots {
			if f.resBoxed[i] {
				out[i] = locals[sl].(*Cell).V
			} else {
				out[i] = locals[sl]
			}
		}
		return out
	case res != nil:
		return res
	}
	out := make([]Value, len(f.allResults)) // recovered: zero values
	for i, t := range f.allResults {
		out[i] = zeroValue(t)
	}
	return out
}

func (in *Interp) vmLoop(f *vmFunc, locals []Value, caps []*Cell, dp, fr *Frame) []Value {
	st := make([]Value, 0, 16)
	code := f.code
	pc := 0
	for {
		ins := &code[pc]
		pc++
		switch ins.op {
		case opConst:
			st = append(st, ins.x)
		case opLoad:
			st = append(st, locals[ins.a])
		case opStore:
			locals[ins.a] = st[len(st)-1]
			st = st[:len(st)-1]
		case opStoreAgg:
			locals[ins.a] = merge(locals[ins.a], st[len(st)-1], ins.x.(types.Type))
			st = st[:len(st)-1]
		case opLoadBox:
			st = append(st, locals[ins.a].(*Cell).V)
		case opStoreBox:
			cell := locals[ins.a].(*Cell)
			if t, ok := ins.x.(types.Type); ok {
				cell.V = merge(cell.V, st[len(st)-1], t)
			} else {
				cell.V = st[len(st)-1]
			}
			st = st[:len(st)-1]
		case opNewBox:
			locals[ins.a] = &Cell{st[len(st)-1]}
			st = st[:len(st)-1]
		case opBox:
			locals[ins.a] = &Cell{locals[ins.a]}
		case opRebox:
			v := locals[ins.a].(*Cell).V
			if t, _ := ins.x.(types.Type); t != nil {
				v = copyAs(v, t)
			}
			locals[ins.a] = &Cell{v}
		case opLoadCell:
			st = append(st, locals[ins.a])
		case opLoadFree:
			st = append(st, caps[ins.a].V)
		case opStoreFree:
			cell := caps[ins.a]
			if t, ok := ins.x.(types.Type); ok {
				cell.V = merge(cell.V, st[len(st)-1], t)
			} else {
				cell.V = st[len(st)-1]
			}
			st = st[:len(st)-1]
		case opLoadCellFree:
			st = append(st, caps[ins.a])
		case opAddrG:
			st = append(st, in.cellOf(ins.x.(*types.Var), in.root))
		case opLoadG:
			st = append(st, in.cellOf(ins.x.(*types.Var), in.root).V)
		case opStoreG:
			g := ins.x.(*gstore)
			c := in.cellOf(g.v, in.root)
			c.V = merge(c.V, st[len(st)-1], g.t)
			st = st[:len(st)-1]
		case opLoadF:
			st = append(st, in.funcValue(ins.x.(*types.Func)))
		case opPop:
			st = st[:len(st)-1]
		case opDup:
			st = append(st, st[len(st)-1])
		case opJmp:
			pc = int(ins.a)
		case opJmpF:
			b := st[len(st)-1].(bool)
			st = st[:len(st)-1]
			if !b {
				pc = int(ins.a)
			}
		case opJmpT:
			b := st[len(st)-1].(bool)
			st = st[:len(st)-1]
			if b {
				pc = int(ins.a)
			}
		case opJmpFKeep:
			if !st[len(st)-1].(bool) {
				pc = int(ins.a)
			}
		case opJmpTKeep:
			if st[len(st)-1].(bool) {
				pc = int(ins.a)
			}
		case opAddI:
			n := len(st)
			st[n-2] = st[n-2].(int64) + st[n-1].(int64)
			st = st[:n-1]
		case opSubI:
			n := len(st)
			st[n-2] = st[n-2].(int64) - st[n-1].(int64)
			st = st[:n-1]
		case opMulI:
			n := len(st)
			st[n-2] = st[n-2].(int64) * st[n-1].(int64)
			st = st[:n-1]
		case opLtI:
			n := len(st)
			st[n-2] = st[n-2].(int64) < st[n-1].(int64)
			st = st[:n-1]
		case opLeI:
			n := len(st)
			st[n-2] = st[n-2].(int64) <= st[n-1].(int64)
			st = st[:n-1]
		case opGtI:
			n := len(st)
			st[n-2] = st[n-2].(int64) > st[n-1].(int64)
			st = st[:n-1]
		case opGeI:
			n := len(st)
			st[n-2] = st[n-2].(int64) >= st[n-1].(int64)
			st = st[:n-1]
		case opEqI:
			n := len(st)
			st[n-2] = st[n-2].(int64) == st[n-1].(int64)
			st = st[:n-1]
		case opNeI:
			n := len(st)
			st[n-2] = st[n-2].(int64) != st[n-1].(int64)
			st = st[:n-1]
		case opArith:
			info := ins.x.(*opInfo)
			n := len(st)
			st[n-2] = in.arith(info.op, st[n-2], st[n-1], info.t)
			st = st[:n-1]
		case opShift:
			info := ins.x.(*opInfo)
			n := len(st)
			st[n-2] = in.shift(info.op, st[n-2], st[n-1], info.t, info.t2)
			st = st[:n-1]
		case opCmp:
			info := ins.x.(*opInfo)
			n := len(st)
			st[n-2] = in.compare(info.op, st[n-2], st[n-1], info.t)
			st = st[:n-1]
		case opIsNil:
			n := len(st)
			isNil := in.isNilVal(st[n-1], ins.x.(types.Type))
			st[n-1] = isNil == (ins.a == 1)
		case opNot:
			st[len(st)-1] = !st[len(st)-1].(bool)
		case opNeg:
			n := len(st)
			st[n-1] = negate(st[n-1], ins.x.(types.Type))
		case opCompl:
			n := len(st)
			b := under(ins.x.(types.Type)).(*types.Basic)
			if b.Info()&types.IsUnsigned != 0 {
				st[n-1] = wrapUint(^st[n-1].(uint64), b.Kind())
			} else {
				st[n-1] = wrapInt(^st[n-1].(int64), b.Kind())
			}
		case opIndex:
			n := len(st)
			st[n-2] = in.indexVal(st[n-2], st[n-1], ins.x.(types.Type))
			st = st[:n-1]
		case opIndex2:
			n := len(st)
			mt := under(ins.x.(types.Type)).(*types.Map)
			m, _ := st[n-2].(*MapVal)
			v, ok := m.get(st[n-1])
			if !ok {
				v = zeroValue(mt.Elem())
			}
			st[n-2] = v
			st[n-1] = ok
		case opSlice:
			flags := int(ins.a)
			var bounds [3]*int
			for i := 2; i >= 0; i-- {
				if flags&(1<<i) != 0 {
					v := int(toInt(st[len(st)-1]))
					st = st[:len(st)-1]
					bounds[i] = &v
				}
			}
			n := len(st)
			st[n-1] = in.sliceVal(st[n-1], ins.x.(types.Type), bounds[0], bounds[1], bounds[2])
		case opField:
			fi := ins.x.(*fieldInfo)
			n := len(st)
			v, _, _, _ := in.walkFields(st[n-1], fi.xt, fi.path)
			st[n-1] = v
		case opDeref:
			n := len(st)
			st[n-1] = in.deref(st[n-1], ins.x.(types.Type))
		case opConvA:
			ci := ins.x.(*convInfo)
			n := len(st)
			st[n-1] = in.convertAssign(st[n-1], ci.from, ci.to)
		case opConv:
			ci := ins.x.(*convInfo)
			n := len(st)
			st[n-1] = in.convert(st[n-1], ci.from, ci.to)

		case opCallStatic:
			ci := ins.x.(*callInfo)
			if ci.val == nil {
				ci.val = in.funcValue(ci.fn)
			}
			argc := int(ins.a)
			res := in.callWith(ci.val, nil, false, st[len(st)-argc:])
			st = st[:len(st)-argc]
			st = pushResults(st, res, int(ins.b))
		case opCallMethod:
			ci := ins.x.(*callInfo)
			argc := int(ins.a)
			base := st[len(st)-argc-1]
			fn, recv := in.resolveMethod(base, ci.xt, ci.path, ci.fn, func() Value { return base })
			res := in.callWith(fn, recv, true, st[len(st)-argc:])
			st = st[:len(st)-argc-1]
			st = pushResults(st, res, int(ins.b))
		case opCallValue:
			argc := int(ins.a)
			fv := st[len(st)-argc-1]
			res := in.callWith(fv, nil, false, st[len(st)-argc:])
			st = st[:len(st)-argc-1]
			st = pushResults(st, res, int(ins.b))
		case opRet:
			n := int(ins.a)
			if n <= 0 {
				return nil
			}
			res := make([]Value, n)
			copy(res, st[len(st)-n:])
			return res

		case opMkLoc:
			li := ins.x.(*locInfo)
			n := len(st)
			switch li.kind {
			case 0:
				l := in.locIndex(st[n-2], st[n-1], li.xt)
				st = st[:n-1]
				st[n-2] = l
			case 1:
				_, ft, parent, idx := in.walkFields(st[n-1], li.xt, li.path)
				st[n-1] = loc{owner: parent, idx: idx, t: ft}
			default:
				st[n-1] = in.locDeref(st[n-1], li.elem)
			}
		case opGetLoc:
			n := len(st)
			st[n-1] = in.get(st[n-1].(loc))
		case opSetLoc:
			n := len(st)
			in.set(st[n-2].(loc), st[n-1])
			st = st[:n-2]
		case opUntuple:
			t := st[len(st)-1].(Tuple)
			st = st[:len(st)-1]
			st = append(st, t...)
		case opPack:
			n := int(ins.a)
			if n == 0 {
				st = append(st, Slice{})
			} else {
				vs := append([]Value(nil), st[len(st)-n:]...)
				st = st[:len(st)-n]
				st = append(st, mkSlice(vs))
			}
		case opMakeLit:
			li := ins.x.(*litInfo)
			vals := st[len(st)-li.n:]
			lit := in.buildLitVals(li, vals)
			st = st[:len(st)-li.n]
			st = append(st, lit)
		case opAssert:
			ai := ins.x.(*assertInfo)
			v := st[len(st)-1]
			st = st[:len(st)-1]
			st = append(st, in.assertVal(v, ai.src, ai.t, ins.a == 1)...)
		case opZero:
			st = append(st, zeroValue(ins.x.(types.Type)))
		case opIterInit:
			n := len(st)
			st[n-1] = newIter(st[n-1], ins.x.(types.Type), ins.a == 1, in)
		case opIterNext:
			k, v, ok := locals[ins.b].(*iter).next()
			if !ok {
				pc = int(ins.a)
			} else {
				st = append(st, k, v)
			}

		case opLen:
			n := len(st)
			st[n-1] = in.lenCapVal(st[n-1], ins.x.(types.Type), ins.a == 1)
		case opAppend:
			k := int(ins.a)
			vs := append([]Value(nil), st[len(st)-k:]...)
			st = st[:len(st)-k]
			n := len(st)
			st[n-1] = appendVals(st[n-1].(Slice), vs, ins.x.(types.Type))
		case opAppendSpread:
			n := len(st)
			st[n-2] = appendSpread(st[n-2].(Slice), st[n-1], ins.x.(types.Type))
			st = st[:n-1]
		case opCopy:
			n := len(st)
			st[n-2] = copyBuiltin(st[n-2].(Slice), st[n-1], ins.x.(types.Type))
			st = st[:n-1]
		case opDelete:
			n := len(st)
			m, _ := st[n-2].(*MapVal)
			m.del(st[n-1])
			st = st[:n-2]
		case opMake:
			k := int(ins.a)
			sizes := make([]int64, k)
			for i := 0; i < k; i++ {
				sizes[i] = toInt(st[len(st)-k+i])
			}
			st = st[:len(st)-k]
			st = append(st, in.makeVal(ins.x.(*makeInfo).t, sizes))
		case opNew:
			t := ins.x.(types.Type)
			z := zeroValue(t)
			if isAgg(t) {
				st = append(st, z)
			} else {
				st = append(st, &Cell{z})
			}
		case opPanic:
			panic(&Panic{Val: st[len(st)-1]})
		case opPrint:
			pi := ins.x.(*printInfo)
			argc := int(ins.a)
			out := ""
			for i := 0; i < argc; i++ {
				if i > 0 && pi.ln {
					out += " "
				}
				out += in.printArg(st[len(st)-argc+i], pi.ts[i])
			}
			if pi.ln {
				out += "\n"
			}
			fmt.Fprint(in.Stderr, out)
			st = st[:len(st)-argc]
		case opRecover:
			if dp == nil || dp.panic == nil {
				st = append(st, nil)
			} else {
				st = append(st, dp.panic.Val)
				dp.panic = nil
			}
		case opClose:
			in.chanClose(asChan(st[len(st)-1]))
			st = st[:len(st)-1]
		case opSend:
			n := len(st)
			in.chanSend(asChan(st[n-2]), st[n-1])
			st = st[:n-2]
		case opRecv:
			n := len(st)
			v, ok := in.chanRecv(asChan(st[n-1]))
			st[n-1] = v
			if ins.a == 1 {
				st = append(st, ok)
			}
		case opSelect:
			info := ins.x.(*selInfo)
			cases := make([]selCase, len(info.sends))
			for i := len(cases) - 1; i >= 0; i-- {
				if info.sends[i] {
					cases[i] = selCase{ch: asChan(st[len(st)-2]), send: true, val: st[len(st)-1]}
					st = st[:len(st)-2]
				} else {
					cases[i] = selCase{ch: asChan(st[len(st)-1])}
					st = st[:len(st)-1]
				}
			}
			idx, val, ok := in.selectOp(cases, info.def)
			st = append(st, int64(idx), val, ok)
		case opMatch:
			iv, _ := st[len(st)-1].(*Iface)
			st[len(st)-1] = iv != nil && in.matches(iv, ins.x.(types.Type))
		case opUnbox:
			n := len(st)
			st[n-1] = in.unbox(st[n-1].(*Iface), ins.x.(types.Type))
		case opAddrLoc:
			n := len(st)
			st[n-1] = in.locAddr(st[n-1].(loc))
		case opMkClosure:
			ci := ins.x.(*closureInfo)
			cl := &Closure{name: "func literal", sig: ci.sig, vm: ci.fn, vmState: 1}
			if len(ci.caps) > 0 {
				cl.caps = make([]*Cell, len(ci.caps))
				for i, cs := range ci.caps {
					if cs.free {
						cl.caps[i] = caps[cs.idx]
					} else {
						cl.caps[i] = locals[cs.idx].(*Cell)
					}
				}
			}
			st = append(st, cl)
		case opMethodVal:
			ci := ins.x.(*callInfo)
			n := len(st)
			base := st[n-1]
			fn, recv := in.resolveMethod(base, ci.xt, ci.path, ci.fn, func() Value { return base })
			st[n-1] = &Bound{fn: fn, recv: recv}
		case opDefer:
			di := ins.x.(*deferInfo)
			argc := int(ins.a)
			var thunk func()
			switch di.kind {
			case 3:
				ch := asChan(st[len(st)-1])
				thunk = func() { in.chanClose(ch) }
				st = st[:len(st)-1]
			default:
				args := append([]Value(nil), st[len(st)-argc:]...)
				st = st[:len(st)-argc]
				switch di.kind {
				case 0:
					fv := st[len(st)-1]
					st = st[:len(st)-1]
					thunk = func() { in.callWith(fv, nil, false, args) }
				case 1:
					if di.ci.val == nil {
						di.ci.val = in.funcValue(di.ci.fn)
					}
					fv := di.ci.val
					thunk = func() { in.callWith(fv, nil, false, args) }
				default:
					base := st[len(st)-1]
					st = st[:len(st)-1]
					fn, recv := in.resolveMethod(base, di.ci.xt, di.ci.path, di.ci.fn, func() Value { return base })
					thunk = func() { in.callWith(fn, recv, true, args) }
				}
			}
			if di.isGo {
				in.spawn(thunk)
			} else {
				fr.defers = append(fr.defers, thunk)
			}
		default:
			panic("interp: bad opcode")
		}
	}
}

func pushResults(st []Value, res []Value, nres int) []Value {
	switch nres {
	case 0:
	case 1:
		st = append(st, res[0])
	default:
		st = append(st, Tuple(res))
	}
	return st
}

func negate(x Value, t types.Type) Value {
	b := under(t).(*types.Basic)
	switch {
	case b.Info()&types.IsFloat != 0:
		return -x.(float64)
	case b.Info()&types.IsUnsigned != 0:
		return wrapUint(-x.(uint64), b.Kind())
	}
	return wrapInt(-x.(int64), b.Kind())
}

// buildLitVals assembles a composite literal from its already evaluated
// elements.
func (in *Interp) buildLitVals(li *litInfo, vals []Value) Value {
	switch u := under(li.t).(type) {
	case *types.Struct:
		sv := zeroValue(li.t).(*StructVal)
		for i, v := range vals {
			sv.Fields[li.pos[i]] = v
		}
		return sv
	case *types.Array:
		av := zeroValue(li.t).(*ArrayVal)
		for i, v := range vals {
			av.Elems[li.pos[i]] = v
		}
		return av
	case *types.Slice:
		n := 0
		for _, p := range li.pos {
			if p+1 > n {
				n = p + 1
			}
		}
		elems := make([]Value, n)
		for i, v := range vals {
			elems[li.pos[i]] = v
		}
		for i, v := range elems {
			if v == nil {
				elems[i] = zeroValue(u.Elem())
			}
		}
		return mkSlice(elems)
	case *types.Map:
		m := newMap(u.Key())
		for i := 0; i < len(vals); i += 2 {
			m.set(vals[i], vals[i+1])
		}
		return m
	}
	panic("interp: bad literal")
}

var _ = token.ADD
