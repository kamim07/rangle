package motion_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Hosi121/rangle/motion"
)

func TestReasonsAreShared(t *testing.T) {
	for reason, w := range motion.Reasons {
		if w.Japanese == "" || w.English == "" {
			t.Errorf("%s has no words", reason)
		}
	}
	var want bytes.Buffer
	e := json.NewEncoder(&want)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(motion.Reasons); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(fixtures, "reasons.json")
	if *update {
		if err := os.WriteFile(file, want.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want.Bytes()) {
		t.Errorf("reasons.json differs from Reasons, run with -motion.update: %v", err)
	}
}
