package types_test

import (
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xiaobaowan1988/fake-go/parser"
	"github.com/xiaobaowan1988/fake-go/types"
)

// TestStress type-checks randomly mutated copies of testdata/ok.fg. Whatever
// the input, the checker must neither panic nor hang. STRESS_N and
// STRESS_SEED allow longer runs.
func TestStress(t *testing.T) {
	n, seed := 1500, int64(3)
	if v, err := strconv.Atoi(os.Getenv("STRESS_N")); err == nil {
		n = v
	}
	if v, err := strconv.Atoi(os.Getenv("STRESS_SEED")); err == nil {
		seed = int64(v)
	}
	im := types.NewStubImporter()
	base, _ := os.ReadFile("testdata/ok.fg")
	lines := strings.Split(string(base), "\n")
	words := strings.Fields(`x y T int string nil 1 "s" ( ) { } [ ] , . := = + - * & <- func struct interface map chan return if for range switch case default go defer var const type`)
	rng := rand.New(rand.NewSource(seed))
	checked, parsedOK := 0, 0
	for i := 0; i < n; i++ {
		ls := append([]string(nil), lines...)
		for k := 0; k < 1+rng.Intn(3); k++ {
			n := rng.Intn(len(ls))
			switch rng.Intn(4) {
			case 0:
				ls = append(ls[:n], ls[n+1:]...)
			case 1:
				fs := strings.Fields(ls[n])
				if len(fs) > 0 {
					fs[rng.Intn(len(fs))] = words[rng.Intn(len(words))]
					ls[n] = strings.Join(fs, " ")
				}
			case 2:
				ls[n] = ls[rng.Intn(len(ls))]
			case 3:
				fs := strings.Fields(ls[n])
				if len(fs) > 1 {
					j := rng.Intn(len(fs))
					fs = append(fs[:j], fs[j+1:]...)
					ls[n] = strings.Join(fs, " ")
				}
			}
		}
		src := strings.Join(ls, "\n")
		f, perrs := parser.ParseFile([]byte(src))
		if len(perrs) == 0 {
			parsedOK++
		}
		checked++
		done := make(chan interface{}, 1)
		go func() {
			defer func() { done <- recover() }()
			types.Check("main", f, &types.Config{Importer: im}, nil)
		}()
		select {
		case r := <-done:
			if r != nil {
				os.WriteFile("stress_crash.fg", []byte(src), 0o644)
				t.Fatalf("panic: %v (parse errors: %d)", r, len(perrs))
			}
		case <-time.After(5 * time.Second):
			os.WriteFile("stress_hang.fg", []byte(src), 0o644)
			t.Fatalf("hang")
		}
	}
	t.Logf("checked %d, parse-clean %d", checked, parsedOK)
}
