// Package gc is a teaching demo of garbage collection. It is independent of
// the interpreter (which simply uses Go's collector): it simulates a small
// heap of objects with pointer fields and implements three classic
// algorithms over it:
//
//   - Heap.Collect:       stop-the-world mark-sweep
//   - Heap.StartCycle/Step/Write: incremental tri-color mark-sweep with a
//     Dijkstra-style insertion write barrier
//   - Semispace:          Cheney's copying collector on raw "memory"
package gc

import "fmt"

// Color is the tri-color marking state of an object.
type Color uint8

const (
	White Color = iota // not reached (yet): garbage if still white at the end
	Gray               // reached, but its fields are not scanned yet
	Black              // reached and fully scanned
)

func (c Color) String() string { return [...]string{"white", "gray", "black"}[c] }

// Obj is a heap object: Data is a scalar payload, Refs are pointer fields.
type Obj struct {
	ID    int
	Data  int
	Refs  []*Obj
	color Color
	dead  bool
}

// Size is the cost of an object in heap words: one header word plus fields.
func (o *Obj) Size() int { return 2 + len(o.Refs) }

// Stats counts collector activity.
type Stats struct {
	Cycles    int // completed collection cycles
	Allocated int // objects ever allocated
	Freed     int // objects ever reclaimed
	Marked    int // objects marked in the last cycle
}

// Heap is a fixed-capacity heap. Roots stand in for stack and global
// variables: everything reachable from them is live.
type Heap struct {
	Capacity int
	Roots    []*Obj
	Stats    Stats

	objs   []*Obj // every allocated, not yet freed object
	used   int
	nextID int

	marking bool   // an incremental cycle is in progress
	gray    []*Obj // the gray worklist

	lastFreed int
}

// NewHeap returns an empty heap that holds capacity words.
func NewHeap(capacity int) *Heap { return &Heap{Capacity: capacity} }

// Used returns the number of words in use (live or not yet swept).
func (h *Heap) Used() int { return h.used }

// Live returns the number of objects currently allocated.
func (h *Heap) Live() int { return len(h.objs) }

// Alloc allocates an object with nrefs pointer fields. When the heap is full
// it first collects (finishing an incremental cycle if one is running); if
// that does not free enough space it panics with "out of memory".
func (h *Heap) Alloc(nrefs int) *Obj {
	o := &Obj{Refs: make([]*Obj, nrefs)}
	if h.used+o.Size() > h.Capacity {
		h.Collect()
		if h.used+o.Size() > h.Capacity {
			panic(fmt.Sprintf("gc: out of memory (%d/%d words used)", h.used, h.Capacity))
		}
	}
	h.nextID++
	o.ID = h.nextID
	if h.marking {
		o.color = Black // allocate black: it cannot be reached through a white object we will free
	}
	h.objs = append(h.objs, o)
	h.used += o.Size()
	h.Stats.Allocated++
	return o
}

// Push adds a root and returns it.
func (h *Heap) Push(o *Obj) *Obj { h.Roots = append(h.Roots, o); return o }

// Pop drops the most recently pushed root.
func (h *Heap) Pop() { h.Roots = h.Roots[:len(h.Roots)-1] }

// ---------------------------------------------------------------------------
// Stop-the-world mark-sweep

// Collect runs a complete mark-sweep collection and returns the number of
// words reclaimed. If an incremental cycle is in progress it is finished.
func (h *Heap) Collect() int {
	if !h.marking {
		h.StartCycle()
	}
	for !h.Step(1 << 30) {
	}
	return h.lastFreed
}

// ---------------------------------------------------------------------------
// Incremental tri-color mark-sweep
//
// Invariant while marking: no black object points to a white object. The
// collector keeps it by shading gray everything the mutator stores into a
// field (Write), and by allocating new objects black. Without the barrier a
// mutator could hide a live white object behind a black one and lose it.

// StartCycle begins a collection: everything is white, the roots are gray.
func (h *Heap) StartCycle() {
	if h.marking {
		return
	}
	h.marking = true
	h.gray = h.gray[:0]
	for _, o := range h.objs {
		o.color = White
	}
	for _, r := range h.Roots {
		h.shade(r)
	}
}

func (h *Heap) shade(o *Obj) {
	if o != nil && o.color == White {
		o.color = Gray
		h.gray = append(h.gray, o)
	}
}

// Marking reports whether an incremental cycle is in progress.
func (h *Heap) Marking() bool { return h.marking }

// GrayCount is the size of the worklist.
func (h *Heap) GrayCount() int { return len(h.gray) }

// Step does at most budget units of marking work (one unit = scanning one
// object). When the worklist is empty it re-scans the roots (the mutator may
// have loaded new references into them), sweeps and returns true.
func (h *Heap) Step(budget int) bool {
	if !h.marking {
		return true
	}
	for ; budget > 0 && len(h.gray) > 0; budget-- {
		o := h.gray[len(h.gray)-1]
		h.gray = h.gray[:len(h.gray)-1]
		for _, c := range o.Refs {
			h.shade(c)
		}
		o.color = Black
	}
	if len(h.gray) > 0 {
		return false
	}
	for _, r := range h.Roots { // roots have no write barrier: re-scan them
		h.shade(r)
	}
	if len(h.gray) > 0 {
		return false
	}
	h.sweep()
	return true
}

// Write stores v into o.Refs[i] through the write barrier.
func (h *Heap) Write(o *Obj, i int, v *Obj) {
	if h.marking {
		h.shade(v)
	}
	o.Refs[i] = v
}

func (h *Heap) sweep() {
	live := h.objs[:0]
	freed, marked := 0, 0
	for _, o := range h.objs {
		if o.color == White {
			o.dead = true
			h.used -= o.Size()
			freed += o.Size()
			h.Stats.Freed++
			continue
		}
		marked++
		o.color = White
		live = append(live, o)
	}
	for i := len(live); i < len(h.objs); i++ {
		h.objs[i] = nil
	}
	h.objs = live
	h.lastFreed = freed
	h.Stats.Marked = marked
	h.Stats.Cycles++
	h.marking = false
}

// Dead reports whether o has been reclaimed (use after free).
func (o *Obj) Dead() bool { return o.dead }

// Reachable computes, independently of the collector, the set of objects
// reachable from the roots. It is the oracle used by the tests.
func (h *Heap) Reachable() map[*Obj]bool {
	seen := map[*Obj]bool{}
	var walk func(o *Obj)
	walk = func(o *Obj) {
		if o == nil || seen[o] {
			return
		}
		seen[o] = true
		for _, c := range o.Refs {
			walk(c)
		}
	}
	for _, r := range h.Roots {
		walk(r)
	}
	return seen
}
