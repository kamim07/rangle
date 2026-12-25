//go:build js && wasm

// rangle-motion-web is the solver for browsers. It runs in a worker of its own
// (apps/web/viewer/src/engine-worker.js), takes bytes and gives bytes and JSON,
// and never asks for anything from a network.
//
// It defines one global object, rangleMotion. Each of its functions takes an
// array of files (Uint8Array) and a text, and returns
//
//	{file: Uint8Array, json: string}   whichever of the two the function has
//	{failure: string}                  JSON of {code, reason, message, report}
//
// A panic ends the program. It is not caught here: the worker notices and is
// replaced, which also covers what Go cannot catch, such as a lack of memory.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"syscall/js"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/compare"
	"github.com/Hosi121/rangle/motion/export"
)

func main() {
	js.Global().Set("rangleMotion", js.ValueOf(map[string]any{
		"solve":   offer(solve),
		"export":  offer(convert),
		"inspect": offer(inspect),
		"compare": offer(contrast),
	}))
	select {}
}

type failure struct {
	Code    string         `json:"code"`
	Reason  string         `json:"reason"`
	Message string         `json:"message"`
	Report  *motion.Report `json:"report,omitempty"`
}

func (f *failure) Error() string { return f.Code + ": " + f.Message }

// An operation answers with a file, with a value that becomes JSON, or both.
type operation func(files [][]byte, text string) (file []byte, value any, err error)

func offer(run operation) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		files := make([][]byte, args[0].Length())
		for i := range files {
			files[i] = make([]byte, args[0].Index(i).Length())
			js.CopyBytesToGo(files[i], args[0].Index(i))
		}
		file, value, err := run(files, args[1].String())
		if err != nil {
			return map[string]any{"failure": text(explain(err))}
		}
		answer := map[string]any{}
		if file != nil {
			array := js.Global().Get("Uint8Array").New(len(file))
			js.CopyBytesToJS(array, file)
			answer["file"] = array
		}
		if value != nil {
			answer["json"] = text(value)
		}
		return answer
	})
}

func text(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err) // a number that is not one: the result is not to be trusted
	}
	return string(data)
}

func unusable(message string) error {
	return &failure{Code: "invalid_request", Reason: "invalid_options", Message: message}
}

func explain(err error) *failure {
	var known *failure
	var problem *motion.Problem
	switch {
	case errors.As(err, &known):
		return known
	case errors.As(err, &problem):
		return &failure{Code: problem.Code, Reason: problem.Reason, Message: problem.Message}
	}
	return &failure{Code: "invalid_request", Reason: "invalid_request", Message: err.Error()}
}

// solve takes tracks and the fields of motion.Options in JSON, written as in
// {"stature": 1.7, "partial": true}. A name that this version does not know is
// refused: ignoring it would answer another question than the one asked.
func solve(files [][]byte, text string) ([]byte, any, error) {
	var options motion.Options
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&options); err != nil {
		return nil, nil, unusable("options: " + err.Error())
	}
	// Said before the work begins, and not as if the recording were at fault.
	if h := options.Stature; h != 0 && !(h >= 0.7 && h <= 2.5) {
		return nil, nil, unusable(fmt.Sprintf("a height of %v m is out of range", h))
	}
	if rate := options.FrameRate; rate != 0 && !(rate >= 10 && rate <= 120 && rate == math.Trunc(rate)) {
		return nil, nil, unusable(fmt.Sprintf("a rate of %v is not a whole number from 10 to 120", rate))
	}
	tracks := make([]*motion.Track, len(files))
	for i, data := range files {
		var err error
		if tracks[i], err = motion.ParseTrack(data); err != nil {
			return nil, nil, fmt.Errorf("track %d: %w", i+1, err)
		}
	}
	m, report, err := motion.Solve(tracks, options)
	if err != nil {
		refused := explain(err)
		refused.Report = report
		return nil, nil, refused
	}
	file, err := m.Compact(motion.DefaultTolerance)
	return file, report, err
}

// convert takes one movement and the name of a format of package export.
func convert(files [][]byte, format string) ([]byte, any, error) {
	m, err := movement(files, 0)
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	err = export.Write(&out, m, format)
	return out.Bytes(), nil, err
}

func inspect(files [][]byte, _ string) ([]byte, any, error) {
	if len(files) != 1 {
		return nil, nil, errors.New("one file is needed")
	}
	summary, err := motion.Inspect(files[0])
	return nil, summary, err
}

// contrast takes the movement of a teacher and the one of a learner.
func contrast(files [][]byte, _ string) ([]byte, any, error) {
	teacher, err := movement(files, 0)
	if err != nil {
		return nil, nil, err
	}
	learner, err := movement(files, 1)
	if err != nil {
		return nil, nil, err
	}
	result, err := compare.Movements(teacher, learner)
	if err != nil {
		return nil, nil, err // a nil pointer would become the JSON "null"
	}
	return nil, result, nil
}

func movement(files [][]byte, i int) (*motion.Motion, error) {
	if i >= len(files) {
		return nil, errors.New("a movement is missing")
	}
	return motion.Parse(files[i])
}
