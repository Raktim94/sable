package compiler_test

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// sableFloat renders f the way Sable prints a Float: shortest digits that round-trip (Go's 'e' -1 format),
// positional for 1e-5 <= |f| < 1e15, otherwise d.ddde+X.
func sableFloat(f float64) string {
	if f == 0 {
		return "0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	es := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde+XX
	mant, exps, _ := strings.Cut(es, "e")
	x, _ := strconv.Atoi(exps)
	digits := strings.Replace(mant, ".", "", 1)
	if x >= 15 || x < -5 {
		out := digits[:1]
		if len(digits) > 1 {
			out += "." + digits[1:]
		}
		if x < 0 {
			return sign + out + "e-" + strconv.Itoa(-x)
		}
		return sign + out + "e+" + strconv.Itoa(x)
	}
	k := x + 1
	switch {
	case k <= 0:
		return sign + "0." + strings.Repeat("0", -k) + digits
	case k >= len(digits):
		return sign + digits + strings.Repeat("0", k-len(digits))
	}
	return sign + digits[:k] + "." + digits[k:]
}

// TestFloatPrintingShortestRoundTrip prints thousands of floats (random bit patterns, decimals, boundaries)
// and compares with Go's shortest formatting.
func TestFloatPrintingShortestRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	vals := []float64{0.1 + 0.2, 1.0 / 3.0, 5e-324, math.MaxFloat64, math.SmallestNonzeroFloat64 * 3, 2.2250738585072014e-308,
		1e15, 1e-5, 9.999999999999999e14, 1e22, 1e23, 123456789.123456789, 4503599627370497, 9007199254740993, 0.5, 100, 1e9,
		999999999.9999999, 0.000001, 0.00001, 0.0000099999, 2.5, 1234567.891, 8.41e21, 5e-5, 1.5e-7, 9.5367431640625e-7,
		math.Float64frombits(0x0010000000000000), math.Float64frombits(0x0010000000000001), math.Float64frombits(0x7fefffffffffffff),
		math.Float64frombits(0x4340000000000000), math.Float64frombits(0x3ff0000000000001)}
	for i := 0; i < 20000; i++ {
		f := math.Float64frombits(rng.Uint64())
		if math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		vals = append(vals, f)
	}
	for i := 0; i < 1500; i++ { // human-looking decimals
		vals = append(vals, float64(rng.Intn(1000000))/math.Pow(10, float64(rng.Intn(8))))
		vals = append(vals, rng.Float64()*math.Pow(10, float64(rng.Intn(40)-20)))
	}
	var src, want strings.Builder
	src.WriteString("fn main() {\n")
	for _, f := range vals {
		lit := strconv.FormatFloat(math.Abs(f), 'e', -1, 64)
		if !strings.Contains(lit, ".") {
			lit = strings.Replace(lit, "e", ".0e", 1)
		}
		neg := ""
		if f < 0 {
			neg = "-"
		}
		if f == 0 {
			lit, neg = "0.0", ""
		}
		fmt.Fprintf(&src, "    println(%s%s)\n", neg, lit)
		want.WriteString(sableFloat(f) + "\n")
	}
	src.WriteString("}\n")
	path := filepath.Join(t.TempDir(), "floats.sb")
	if err := os.WriteFile(path, []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	got, code := run(t, build(t, path))
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	g, w := strings.Split(got, "\n"), strings.Split(want.String(), "\n")
	if len(g) != len(w) {
		t.Fatalf("got %d lines, want %d", len(g), len(w))
	}
	bad := 0
	for i := range w {
		if g[i] != w[i] {
			t.Errorf("value %d (%v): got %s want %s", i, vals[min(i, len(vals)-1)], g[i], w[i])
			if bad++; bad > 15 {
				break
			}
		}
	}
}
