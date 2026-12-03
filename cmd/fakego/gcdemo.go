package main

import (
	"fmt"

	"github.com/xiaobaowan1988/fake-go/gc"
)

// runGC walks through the three collectors of package gc.
func runGC() int {
	fmt.Println("== 1. stop-the-world mark-sweep (heap of 60 words)")
	h := gc.NewHeap(60)
	keep := h.Push(h.Alloc(1))
	for i := 0; i < 24; i++ {
		o := h.Alloc(2)
		if i%4 == 0 {
			keep.Refs[0] = o // only the most recent of these stays reachable
		}
		fmt.Printf("alloc #%-2d used=%2d/%d live=%2d cycles=%d\n", o.ID, h.Used(), h.Capacity, h.Live(), h.Stats.Cycles)
	}
	fmt.Printf("freed %d objects in %d cycles\n\n", h.Stats.Freed, h.Stats.Cycles)

	fmt.Println("== 2. incremental tri-color marking with a write barrier")
	h = gc.NewHeap(1000)
	a := h.Push(h.Alloc(1))
	b := h.Push(h.Alloc(1))
	w := h.Alloc(0)
	a.Refs[0] = w
	for i := 0; i < 3; i++ {
		h.Alloc(0) // garbage
	}
	h.StartCycle()
	fmt.Printf("cycle started: gray=%d\n", h.GrayCount())
	h.Step(1)
	fmt.Println("mutator moves w from a into b (b is already scanned) ...")
	h.Write(b, 0, w) // the barrier shades w; without it w would be lost
	a.Refs[0] = nil
	for !h.Step(1) {
		fmt.Printf("  step: gray=%d\n", h.GrayCount())
	}
	fmt.Printf("done: w freed=%v, garbage freed=%d, live=%d\n\n", w.Dead(), h.Stats.Freed, h.Live())

	fmt.Println("== 3. Cheney copying collector (two halves of 24 words)")
	s := gc.NewSemispace(24)
	var list int
	s.Roots = append(s.Roots, &list)
	for i := 1; i <= 3; i++ {
		n := s.Alloc(1, 1)
		s.SetScalar(n, 0, i*10)
		s.SetRef(n, 0, list)
		list = n
	}
	fmt.Printf("before: list head at %d, used=%d\n", list, s.Used())
	for i := 0; i < 4; i++ {
		s.Alloc(0, 2) // garbage; collection moves the live list
	}
	s.Collect()
	fmt.Printf("after:  list head at %d, used=%d, collections=%d, copied=%d\n", list, s.Used(), s.Cycles, s.Copies)
	for n := list; n != 0; n = s.Ref(n, 0) {
		fmt.Printf("  node@%d value=%d\n", n, s.Scalar(n, 0))
	}
	return 0
}
