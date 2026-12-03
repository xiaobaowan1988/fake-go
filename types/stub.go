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

type errorString struct {
	s string
}

func (e *errorString) Error() string

func New(text string) error
`,
	"runtime": `package runtime

// rtError is the dynamic type of run-time panics such as index out of range.
type rtError struct {
	msg string
}

func (e *rtError) Error() string
func (e *rtError) RuntimeError()

func Gosched()
`,
	"strconv": `package strconv

func Itoa(i int) string
func Atoi(s string) (int, error)
func Quote(s string) string
func FormatInt(i int64, base int) string
func ParseFloat(s string, bitSize int) (float64, error)
func FormatFloat(f float64, fmt byte, prec, bitSize int) string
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
func Mod(x, y float64) float64
func Trunc(x float64) float64
func Round(x float64) float64
func Log(x float64) float64
func Sin(x float64) float64
func Cos(x float64) float64
func Inf(sign int) float64
func IsNaN(f float64) bool
func IsInf(f float64, sign int) bool
func NaN() float64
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
func Fields(s string) []string
func Count(s, substr string) int
func LastIndex(s, substr string) int
func Trim(s, cutset string) string
func TrimPrefix(s, prefix string) string
func TrimSuffix(s, suffix string) string
func EqualFold(s, t string) bool
func Title(s string) string

type Builder struct {
	buf []byte
}

func (b *Builder) WriteString(s string) (int, error)
func (b *Builder) WriteByte(c byte) error
func (b *Builder) WriteRune(r rune) (int, error)
func (b *Builder) String() string
func (b *Builder) Len() int
func (b *Builder) Reset()
`,
	"os": `package os

var Args []string

func Exit(code int)
`,
	"sort": `package sort

func Ints(x []int)
func Strings(x []string)
func Float64s(x []float64)
func Slice(x any, less func(i, j int) bool)
func SearchInts(a []int, x int) int
`,
	"time": `package time

type Duration int64

const (
	Nanosecond  Duration = 1
	Microsecond          = 1000 * Nanosecond
	Millisecond          = 1000 * Microsecond
	Second               = 1000 * Millisecond
	Minute               = 60 * Second
	Hour                 = 60 * Minute
)

func Sleep(d Duration)
`,
	"sync": `package sync

type Mutex struct {
	locked bool
}

func (m *Mutex) Lock()
func (m *Mutex) Unlock()

type RWMutex struct {
	w bool
	r int
}

func (m *RWMutex) Lock()
func (m *RWMutex) Unlock()
func (m *RWMutex) RLock()
func (m *RWMutex) RUnlock()

type Once struct {
	done bool
}

func (o *Once) Do(f func())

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
