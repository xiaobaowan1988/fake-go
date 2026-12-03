package gc

import "fmt"

// Semispace is Cheney's copying collector on a simulated raw memory of two
// halves ("from" and "to"). Allocation is a pointer bump; collection copies
// the live objects breadth-first into the other half, leaving forwarding
// addresses behind, and then swaps the halves. There is no sweep: garbage is
// simply not copied, and cost is proportional to the live data.
//
// Object layout (in words): [size][nptr][field 0]...[field size-1]. The first
// nptr fields are references (addresses, 0 = nil); the rest are scalars.
// While an object is being evacuated its size word is overwritten with
// forwardMark and its nptr word holds the new address.
type Semispace struct {
	mem    []int
	half   int
	from   int // base address of the active half
	top    int // next free address in the active half
	Roots  []*int
	Copies int // objects copied by all collections
	Cycles int
}

const forwardMark = -1

// NewSemispace returns a heap with two halves of half words each. Address 0
// is reserved so that 0 can be nil.
func NewSemispace(half int) *Semispace {
	s := &Semispace{mem: make([]int, 2*half), half: half}
	s.top = 1
	return s
}

// Used returns the words allocated in the active half.
func (s *Semispace) Used() int { return s.top - s.from }

// Alloc returns the address of a new object with nptr reference fields
// followed by nscalar scalar fields, collecting first if the half is full.
func (s *Semispace) Alloc(nptr, nscalar int) int {
	n := 2 + nptr + nscalar
	if s.top+n > s.from+s.half {
		s.Collect()
		if s.top+n > s.from+s.half {
			panic(fmt.Sprintf("gc: out of memory (%d/%d words live)", s.Used(), s.half))
		}
	}
	a := s.top
	s.top += n
	s.mem[a] = nptr + nscalar
	s.mem[a+1] = nptr
	for i := 2; i < n; i++ {
		s.mem[a+i] = 0
	}
	return a
}

// Ref reads reference field i of the object at a.
func (s *Semispace) Ref(a, i int) int { return s.mem[a+2+i] }

// SetRef writes reference field i of the object at a.
func (s *Semispace) SetRef(a, i, v int) { s.mem[a+2+i] = v }

// Scalar reads scalar field i (counted after the reference fields).
func (s *Semispace) Scalar(a, i int) int { return s.mem[a+2+s.mem[a+1]+i] }

// SetScalar writes scalar field i.
func (s *Semispace) SetScalar(a, i, v int) { s.mem[a+2+s.mem[a+1]+i] = v }

// Collect copies everything reachable from Roots into the other half.
// Roots are pointers to variables holding addresses; they are updated.
func (s *Semispace) Collect() {
	to := s.half
	if s.from == s.half {
		to = 0
	}
	free := to
	if free == 0 {
		free = 1 // keep address 0 for nil
	}
	scan := free
	evacuate := func(a int) int {
		if a == 0 {
			return 0
		}
		if s.mem[a] == forwardMark { // already moved
			return s.mem[a+1]
		}
		n := 2 + s.mem[a]
		copy(s.mem[free:free+n], s.mem[a:a+n])
		s.mem[a] = forwardMark
		s.mem[a+1] = free
		free += n
		s.Copies++
		return s.mem[a+1]
	}
	for _, r := range s.Roots {
		*r = evacuate(*r)
	}
	for scan < free { // breadth-first: the to-space itself is the queue
		nptr := s.mem[scan+1]
		for i := 0; i < nptr; i++ {
			s.mem[scan+2+i] = evacuate(s.mem[scan+2+i])
		}
		scan += 2 + s.mem[scan]
	}
	s.from = to
	s.top = free
	s.Cycles++
}
