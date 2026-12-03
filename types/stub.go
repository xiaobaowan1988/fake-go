package types

import (
	"fmt"

	"github.com/xiaobaowan1988/fake-go/parser"
)

// stubSources declares a small part of the standard library as fake-go
// source. Functions have no bodies: the checker needs only their types, and
// the runtime supplies native implementations later.
var stubSources = map[string]string{
	"io": `package io

type Reader interface {
	Read(p []byte) (n int, err error)
}

type Writer interface {
	Write(p []byte) (n int, err error)
}

var EOF error

func WriteString(w Writer, s string) (n int, err error)
func ReadAll(r Reader) ([]byte, error)
`,
	"bufio": `package bufio

import "io"

type SplitFunc func(data []byte, atEOF bool) (advance int, token []byte, err error)

func ScanLines(data []byte, atEOF bool) (advance int, token []byte, err error)
func ScanWords(data []byte, atEOF bool) (advance int, token []byte, err error)
func ScanRunes(data []byte, atEOF bool) (advance int, token []byte, err error)

type Scanner struct {
	state any
}

func NewScanner(r io.Reader) *Scanner
func (s *Scanner) Scan() bool
func (s *Scanner) Text() string
func (s *Scanner) Err() error
func (s *Scanner) Buffer(buf []byte, max int)
func (s *Scanner) Split(split SplitFunc)

type Reader struct {
	state any
}

func NewReader(r io.Reader) *Reader
func (b *Reader) ReadString(delim byte) (string, error)

type Writer struct {
	state any
}

func NewWriter(w io.Writer) *Writer
func (b *Writer) Write(p []byte) (int, error)
func (b *Writer) WriteString(s string) (int, error)
func (b *Writer) Flush() error
`,
	"path/filepath": `package filepath

func Join(elem ...string) string
func Dir(path string) string
func Base(path string) string
func Abs(path string) (string, error)
`,
	"unicode": `package unicode

func IsLetter(r rune) bool
func IsDigit(r rune) bool
func IsSpace(r rune) bool
func IsUpper(r rune) bool
func IsLower(r rune) bool
func IsPunct(r rune) bool
func ToUpper(r rune) rune
func ToLower(r rune) rune
func ToTitle(r rune) rune
`,
	"unicode/utf8": `package utf8

const RuneError = '\uFFFD'
const RuneSelf = 0x80

func DecodeRune(p []byte) (rune, int)
func DecodeRuneInString(s string) (rune, int)

func RuneCountInString(s string) int
func RuneLen(r rune) int
func ValidString(s string) bool
`,
	"fmt": `package fmt

import "io"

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
func Fprint(w io.Writer, a ...any) (n int, err error)
func Fprintln(w io.Writer, a ...any) (n int, err error)
func Fprintf(w io.Writer, format string, a ...any) (n int, err error)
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
func ParseInt(s string, base int, bitSize int) (int64, error)
func ParseBool(str string) (bool, error)
func Unquote(s string) (string, error)
func QuoteRune(r rune) string
func FormatUint(i uint64, base int) string
func FormatBool(b bool) string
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
func Atan(x float64) float64
func Atan2(y, x float64) float64
func Tan(x float64) float64
func Exp(x float64) float64
func Log2(x float64) float64
func Log10(x float64) float64
func Hypot(p, q float64) float64
func Cbrt(x float64) float64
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
func Map(mapping func(rune) rune, s string) string
func TrimLeft(s, cutset string) string
func TrimRight(s, cutset string) string
func SplitN(s, sep string, n int) []string
func ContainsRune(s string, r rune) bool
func ContainsAny(s, chars string) bool
func IndexByte(s string, c byte) int
func Compare(a, b string) int

type Reader struct {
	state any
}

func NewReader(s string) *Reader
func (r *Reader) Read(p []byte) (n int, err error)
func (r *Reader) Len() int

type Builder struct {
	buf []byte
}

func (b *Builder) WriteString(s string) (int, error)
func (b *Builder) WriteByte(c byte) error
func (b *Builder) WriteRune(r rune) (int, error)
func (b *Builder) String() string
func (b *Builder) Len() int
func (b *Builder) Reset()
func (b *Builder) Write(p []byte) (int, error)
`,
	"os": `package os

import "io"

var Args []string
var Stdin, Stdout, Stderr *File

type FileMode uint32

type File struct {
	fd int
}

func (f *File) Write(p []byte) (n int, err error)
func (f *File) WriteString(s string) (n int, err error)
func (f *File) Read(p []byte) (n int, err error)
func (f *File) Close() error

func Exit(code int)
func ReadFile(name string) ([]byte, error)
func WriteFile(name string, data []byte, perm FileMode) error
func Getenv(key string) string

type DirEntry interface {
	Name() string
	IsDir() bool
}

type FileInfo interface {
	Name() string
	IsDir() bool
}

type dirEnt struct {
	name string
	dir  bool
}

func (d *dirEnt) Name() string
func (d *dirEnt) IsDir() bool

func ReadDir(name string) ([]DirEntry, error)
func Stat(name string) (FileInfo, error)

var _ io.Reader
`,
	"sort": `package sort

func Ints(x []int)
func Strings(x []string)
func Float64s(x []float64)
func Slice(x any, less func(i, j int) bool)
func SearchInts(a []int, x int) int
func Search(n int, f func(int) bool) int
func SliceStable(x any, less func(i, j int) bool)

type Interface interface {
	Len() int
	Less(i, j int) bool
	Swap(i, j int)
}

func Sort(data Interface)
func Stable(data Interface)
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

func (d Duration) Seconds() float64
func (d Duration) Milliseconds() int64
func (d Duration) String() string

type Time struct {
	ns int64
}

func Now() Time
func Since(t Time) Duration
func (t Time) Sub(u Time) Duration
func (t Time) UnixNano() int64
func (t Time) Unix() int64
`,
	"cmp": `package cmp

type Ordered interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64 | ~string
}

func Compare[T Ordered](x, y T) int
func Less[T Ordered](x, y T) bool
`,
	"slices": `package slices

import "cmp"

func Sort[S ~[]E, E cmp.Ordered](x S)
func SortFunc[S ~[]E, E any](x S, cmp func(a, b E) int)
func SortStableFunc[S ~[]E, E any](x S, cmp func(a, b E) int)
func IsSorted[S ~[]E, E cmp.Ordered](x S) bool
func Index[S ~[]E, E comparable](s S, v E) int
func IndexFunc[S ~[]E, E any](s S, f func(E) bool) int
func Contains[S ~[]E, E comparable](s S, v E) bool
func ContainsFunc[S ~[]E, E any](s S, f func(E) bool) bool
func Equal[S ~[]E, E comparable](s1, s2 S) bool
func Reverse[S ~[]E, E any](s S)
func Max[S ~[]E, E cmp.Ordered](x S) E
func Min[S ~[]E, E cmp.Ordered](x S) E
func Clone[S ~[]E, E any](s S) S
func BinarySearch[S ~[]E, E cmp.Ordered](x S, target E) (int, bool)
`,
	"maps": `package maps

func Clone[M ~map[K]V, K comparable, V any](m M) M
func Copy[M1 ~map[K]V, M2 ~map[K]V, K comparable, V any](dst M1, src M2)
func DeleteFunc[M ~map[K]V, K comparable, V any](m M, del func(K, V) bool)
func Equal[M1, M2 ~map[K]V, K, V comparable](m1 M1, m2 M2) bool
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

// StubSource returns the fake-go source of a stub package ("" if unknown).
func StubSource(path string) string { return stubSources[path] }
