package motion

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOneResultEverywhere(t *testing.T) {
	for _, x := range []float64{-40, -2, -0.2, 0, 1e-9, 0.2, 3} {
		if got, want := portableExp(x), math.Exp(x); math.Abs(got-want) > 1e-15*max(1, want)*4 {
			t.Error(x, got, want)
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "_test.go") && strings.Contains(string(data), "math.Exp(") {
			t.Error(name, "uses math.Exp, whose result depends on the processor")
		}
	}
}
