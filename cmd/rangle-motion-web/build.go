//go:build ignore

// Builds the solver for browsers into a folder: engine.wasm, the loader
// wasm_exec.js, which must be the one of the Go version that compiled it, and
// the licence of both. The same source and the same Go give the same bytes.
//
//	go run ./cmd/rangle-motion-web/build.go apps/web/web/viewer/engine
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./cmd/rangle-motion-web/build.go <folder>")
	}
	if err := build(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func build(folder string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return fmt.Errorf("go env: %w", err)
	}
	engine := filepath.Join(folder, "engine.wasm")
	compile := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w", "-o", engine, "github.com/Hosi121/rangle/cmd/rangle-motion-web")
	// The older JSON package makes the file a fifth smaller and writes the same
	// text. When a later Go no longer knows this name, leave it out.
	compile.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "GOWASM=", "GOFLAGS=", "GOEXPERIMENT=nojsonv2")
	compile.Stdout, compile.Stderr = os.Stdout, os.Stderr
	if err := compile.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	if err := os.Chmod(engine, 0o644); err != nil {
		return err
	}
	read := func(name string) ([]byte, error) {
		return os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), name))
	}
	loader, err := read("lib/wasm/wasm_exec.js")
	if err != nil {
		return err
	}
	licence, err := read("LICENSE")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(folder, "wasm_exec.js"), loader, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "LICENSE"), append([]byte("wasm_exec.js and the parts of Go inside engine.wasm:\n\n"), licence...), 0o644)
}
