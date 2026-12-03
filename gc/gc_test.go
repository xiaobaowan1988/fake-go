package gc

import (
	"math/rand"
	"testing"
)

func TestMarkSweepFreesGarbageKeepsCycles(t *testing.T) {
	h := NewHeap(1000)
	a := h.Push(h.Alloc(1))
	b := h.Alloc(1)
	a.Refs[0], b.Refs[0] = b, a // a cycle reachable from the root
	c, d := h.Alloc(1), h.Alloc(1)
	c.Refs[0], d.Refs[0] = d, c // an unreachable cycle: reference counting would leak it
	h.Collect()
	if a.Dead() || b.Dead() || !c.Dead() || !d.Dead() {
		t.Fatalf("dead: a=%v b=%v c=%v d=%v", a.Dead(), b.Dead(), c.Dead(), d.Dead())
	}
	if h.Live() != 2 || h.Used() != 6 {
		t.Errorf("live=%d used=%d, want 2 and 6", h.Live(), h.Used())
	}
}

func TestAllocTriggersCollection(t *testing.T) {
	h := NewHeap(40)
	keep := h.Push(h.Alloc(0))
	for i := 0; i < 100; i++ {
		h.Alloc(2) // garbage immediately
	}
	if h.Stats.Cycles == 0 || keep.Dead() {
		t.Errorf("cycles=%d keepDead=%v", h.Stats.Cycles, keep.Dead())
	}
}

func TestOutOfMemory(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected out-of-memory panic")
		}
	}()
	h := NewHeap(20)
	for {
		h.Push(h.Alloc(1)) // everything stays reachable
	}
}

// Without the write barrier a live object can be hidden from the collector:
// the mutator moves the only reference to w from a gray object into an
// already-black one, and the collector never looks at the black one again.
func TestWriteBarrierMatters(t *testing.T) {
	run := func(barrier bool) bool {
		h := NewHeap(1000)
		gray := h.Push(h.Alloc(1)) // root 0: scanned last (LIFO worklist)
		black := h.Push(h.Alloc(1))
		w := h.Alloc(0)
		gray.Refs[0] = w
		h.StartCycle()
		h.Step(1) // scans `black` only
		if black.color != Black || gray.color != Gray {
			t.Fatalf("setup: black=%v gray=%v", black.color, gray.color)
		}
		if barrier {
			h.Write(black, 0, w)
		} else {
			black.Refs[0] = w
		}
		gray.Refs[0] = nil
		for !h.Step(10) {
		}
		return w.Dead()
	}
	if !run(false) {
		t.Error("without a barrier the live object should have been lost")
	}
	if run(true) {
		t.Error("the write barrier failed to protect a live object")
	}
}

// Random mutator interleaved with incremental steps: nothing reachable is
// ever freed, and everything unreachable at the end of a cycle that was also
// unreachable at its start is freed.
func TestIncrementalRandomized(t *testing.T) {
	for seed := int64(0); seed < 20; seed++ {
		rng := rand.New(rand.NewSource(seed))
		h := NewHeap(1 << 20)
		var all []*Obj
		for i := 0; i < 8; i++ {
			h.Push(h.Alloc(3))
		}
		pick := func() *Obj {
			if len(all) == 0 || rng.Intn(3) == 0 {
				return h.Roots[rng.Intn(len(h.Roots))]
			}
			return all[rng.Intn(len(all))]
		}
		for step := 0; step < 1500; step++ {
			switch rng.Intn(6) {
			case 0, 1:
				o := h.Alloc(rng.Intn(4))
				all = append(all, o)
				if p := pick(); !p.Dead() && len(p.Refs) > 0 {
					h.Write(p, rng.Intn(len(p.Refs)), o)
				}
			case 2, 3:
				p, q := pick(), pick()
				if !p.Dead() && !q.Dead() && len(p.Refs) > 0 {
					h.Write(p, rng.Intn(len(p.Refs)), q)
				}
			case 4:
				if p := pick(); !p.Dead() && len(p.Refs) > 0 {
					p.Refs[rng.Intn(len(p.Refs))] = nil // deleting needs no barrier
				}
			case 5:
				if !h.Marking() {
					h.StartCycle()
				}
				h.Step(1 + rng.Intn(5))
			}
			if step%10 != 0 {
				continue
			}
			for o := range h.Reachable() {
				if o.Dead() {
					t.Fatalf("seed %d step %d: reachable object %d was freed", seed, step, o.ID)
				}
			}
		}
		h.Collect()
		reach := h.Reachable()
		for _, o := range h.objs {
			if !reach[o] && !o.Dead() {
				// allocated-black objects may survive one cycle; a second one removes them
				h.Collect()
				break
			}
		}
		h.Collect()
		if len(h.objs) != len(h.Reachable()) {
			t.Errorf("seed %d: %d objects remain, %d reachable", seed, len(h.objs), len(h.Reachable()))
		}
	}
}

func TestSemispace(t *testing.T) {
	s := NewSemispace(64)
	var list int // a linked list: [next | value]
	s.Roots = []*int{&list}
	for i := 1; i <= 5; i++ {
		n := s.Alloc(1, 1)
		s.SetScalar(n, 0, i)
		s.SetRef(n, 0, list)
		list = n
	}
	for i := 0; i < 100; i++ { // garbage forces several collections
		s.Alloc(0, 3)
	}
	if s.Cycles == 0 {
		t.Fatal("no collection happened")
	}
	var got []int
	for n := list; n != 0; n = s.Ref(n, 0) {
		got = append(got, s.Scalar(n, 0))
	}
	want := []int{5, 4, 3, 2, 1}
	if len(got) != 5 {
		t.Fatalf("list = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("list = %v, want %v", got, want)
		}
	}
	s.Collect()
	if s.Used() != 5*(2+2) {
		t.Errorf("used = %d, want only the live list", s.Used())
	}
}

func TestSemispaceSharingAndCycles(t *testing.T) {
	s := NewSemispace(64)
	a := s.Alloc(2, 0)
	b := s.Alloc(2, 0)
	s.SetRef(a, 0, b)
	s.SetRef(a, 1, b) // shared child must be copied once
	s.SetRef(b, 0, a) // cycle
	s.Roots = []*int{&a}
	s.Collect()
	s.Collect()
	if s.Copies != 4 {
		t.Errorf("copies = %d, want 4 (2 objects x 2 collections)", s.Copies)
	}
	if s.Ref(a, 0) != s.Ref(a, 1) || s.Ref(s.Ref(a, 0), 0) != a {
		t.Error("graph shape changed by copying")
	}
}
