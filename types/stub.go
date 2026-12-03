package types

import (
	"fmt"

	"github.com/xiaobaowan1988/fake-go/parser"
)

// stubSources declares a small part of the standard library as fake-go
// source. Functions have no bodies: the checker needs only their types, and
// the runtime supplies native implementations later.
var stubSources = map[string]string{
	"fmt": `package fmt

type Stringer interface {
	String() string
}

func Print(a ...any) (n int, err error)
func Println(a ...any) (n int, err error)
func Printf(format string, a ...any) (n int, err error)
func Sprint(a ...any) string
func Sprintln(a ...any) string
func Sprintf(format string, a ...any) string
func Errorf(format string, a ...any) error
`,
	"errors": `package errors

func New(text string) error
`,
	"math": `package math

const (
	E       = 2.71828182845904523536028747135266249775724709369995957496696763
	Pi      = 3.14159265358979323846264338327950288419716939937510582097494459
	MaxInt8   = 1<<7 - 1
	MinInt8   = -1 << 7
	MaxInt16  = 1<<15 - 1
	MinInt16  = -1 << 15
	MaxInt32  = 1<<31 - 1
	MinInt32  = -1 << 31
	MaxInt64  = 1<<63 - 1
	MinInt64  = -1 << 63
	MaxInt    = MaxInt64
	MinInt    = MinInt64
	MaxUint8  = 1<<8 - 1
	MaxUint16 = 1<<16 - 1
	MaxUint32 = 1<<32 - 1
	MaxUint64 = 1<<64 - 1
)

func Abs(x float64) float64
func Ceil(x float64) float64
func Floor(x float64) float64
func Max(x, y float64) float64
func Min(x, y float64) float64
func Pow(x, y float64) float64
func Sqrt(x float64) float64
`,
	"strings": `package strings

func Contains(s, substr string) bool
func HasPrefix(s, prefix string) bool
func HasSuffix(s, suffix string) bool
func Index(s, substr string) int
func Join(elems []string, sep string) string
func Repeat(s string, count int) string
func Replace(s, old, new string, n int) string
func Split(s, sep string) []string
func ToLower(s string) string
func ToUpper(s string) string
func TrimSpace(s string) string
`,
	"os": `package os

var Args []string

func Exit(code int)
`,
	"sort": `package sort

func Ints(x []int)
func Strings(x []string)
`,
	"sync": `package sync

type Mutex struct {
	locked bool
}

func (m *Mutex) Lock()
func (m *Mutex) Unlock()

type WaitGroup struct {
	n int
}

func (wg *WaitGroup) Add(delta int)
func (wg *WaitGroup) Done()
func (wg *WaitGroup) Wait()
`,
}

// StubImporter imports the stub packages above. Stub packages may import one
// another.
type StubImporter struct {
	pkgs map[string]*Package
}

func NewStubImporter() *StubImporter {
	return &StubImporter{pkgs: map[string]*Package{}}
}

func (im *StubImporter) Import(path string) (*Package, error) {
	if pkg, ok := im.pkgs[path]; ok {
		return pkg, nil
	}
	src, ok := stubSources[path]
	if !ok {
		return nil, fmt.Errorf("package %s is not available", path)
	}
	file, perrs := parser.ParseFile([]byte(src))
	if len(perrs) > 0 {
		return nil, fmt.Errorf("stub for %s does not parse: %v", path, perrs[0])
	}
	pkg, errs := Check(path, file, &Config{Importer: im, AllowNoBody: true}, nil)
	if len(errs) > 0 {
		return nil, fmt.Errorf("stub for %s does not type-check: %v", path, errs[0])
	}
	im.pkgs[path] = pkg
	return pkg, nil
}
