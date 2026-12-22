// rangle-motion rebuilds a movement from joint tracks, inspects the two binary
// formats, converts a movement for other tools, and offers the solver to other
// applications over HTTP. It never connects to anything by itself.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/export"
)

const usage = `usage:
  rangle-motion solve [-stature metres] [-standard] [-partial] [-rate fps] -o movement.rgm track.rgk track.rgk [track.rgk ...]
  rangle-motion solve -mirror [the same flags] -o movement.rgm person.rgk reflection.rgk
  rangle-motion inspect file.rgm|file.rgk ...
  rangle-motion export -format csv|trc|bvh|vrma|glb|json movement.rgm > out
  rangle-motion serve [-listen 127.0.0.1:8095] [-parallel n]`

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil)).With("service", "rangle-motion")
	if err := run(os.Args[1:], os.Stdout, logger); err != nil {
		var refusal *motion.Problem
		if errors.As(err, &refusal) {
			logger.Error("movement could not be rebuilt", "code", refusal.Code, "message", refusal.Message)
		} else {
			logger.Error("command failed", "error", err)
		}
		os.Exit(1)
	}
}

func run(args []string, out io.Writer, logger *slog.Logger) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "solve":
		return solve(args[1:], out)
	case "inspect":
		return inspect(args[1:], out)
	case "export":
		return convert(args[1:], out)
	case "serve":
		return serve(args[1:], logger)
	}
	return errors.New(usage)
}

func solve(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("solve", flag.ContinueOnError)
	stature := flags.Float64("stature", 0, "height of the person in metres; 0 leaves the size uncertain")
	standard := flags.Bool("standard", false, "replace the person's proportions by the standard body")
	partial := flags.Bool("partial", false, "the detector has no hands or feet: do not count joints that no phone ever reported")
	mirror := flags.Bool("mirror", false, "one phone and a flat mirror: the person, then the reflection as it appears in the same pictures")
	rate := flags.Float64("rate", 30, "poses per second of the result, a whole number whatever the phones recorded")
	name := flags.String("o", "", "file to write")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *name == "" || flags.NArg() < 2 {
		return errors.New("solve needs -o and at least two tracks\n" + usage)
	}
	if err := checkRate(*rate); err != nil {
		return err
	}
	if err := spareRecordings(*name); err != nil {
		return err
	}
	tracks := make([]*motion.Track, flags.NArg())
	for i, path := range flags.Args() {
		data, err := read(path, motion.MaxTrackBytes)
		if err != nil {
			return err
		}
		if tracks[i], err = motion.ParseTrack(data); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
	}
	m, report, err := motion.Solve(tracks, motion.Options{Stature: *stature, Standard: *standard, Partial: *partial, Mirror: *mirror, FrameRate: *rate})
	if err == nil {
		// The movement first: it must not depend on somebody reading the report.
		err = save(*name, m)
	}
	if report != nil {
		if failed := show(out, report); err == nil {
			err = failed
		}
	}
	return err
}

// save writes a movement for its owner only, because it is personal data.
func save(name string, m *motion.Motion) error {
	data, err := m.Compact(motion.DefaultTolerance)
	if err != nil {
		return err
	}
	return os.WriteFile(name, data, 0o600)
}

// spareRecordings refuses to replace what a phone recorded: a mistyped command
// must not destroy the only copy.
func spareRecordings(name string) error {
	data, err := read(name, motion.MaxTrackBytes)
	if err != nil {
		return nil // there is no such file, or it is none of a phone
	}
	if _, err := motion.ParseTrack(data); err == nil {
		return fmt.Errorf("%s is a recording of a phone and is not replaced", filepath.Base(name))
	}
	return nil
}

func inspect(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	for _, path := range args {
		data, err := read(path, motion.MaxMotionBytes)
		if err != nil {
			return err
		}
		summary := map[string]any{"file": filepath.Base(path), "bytes": len(data)}
		if t, trackErr := motion.ParseTrack(data); trackErr == nil {
			seconds := t.Frames[len(t.Frames)-1].Time - t.Frames[0].Time
			summary["kind"], summary["frames"], summary["seconds"] = "track", len(t.Frames), seconds
			summary["width"], summary["height"], summary["up"], summary["clock_sigma"] = t.Width, t.Height, t.Up, t.ClockSigma
		} else {
			m, err := parse(data)
			if err != nil {
				return fmt.Errorf("%s: %w", filepath.Base(path), err)
			}
			summary["kind"], summary["frames"], summary["seconds"] = "motion", len(m.Frames), m.Duration()
			summary["frame_rate"], summary["standard_body"], summary["cameras"] = m.FrameRate, m.Standard, m.Cameras
			summary["error_mm"], summary["measured_percent"] = m.ErrorMM, m.MeasuredPercent
		}
		if err := show(out, summary); err != nil {
			return err
		}
	}
	return nil
}

// parse accepts both forms of a movement.
func parse(data []byte) (*motion.Motion, error) {
	if m, err := motion.ParseMotion(data); err == nil {
		return m, nil
	}
	return motion.ParseCompact(data)
}

func convert(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("export", flag.ContinueOnError)
	format := flags.String("format", "csv", strings.Join(export.Formats, ", ")+" or json")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New(usage)
	}
	data, err := read(flags.Arg(0), motion.MaxMotionBytes)
	if err != nil {
		return err
	}
	m, err := parse(data)
	if err != nil {
		return err
	}
	if *format == "json" {
		return show(out, m)
	}
	return export.Write(out, m, *format)
}

func read(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", filepath.Base(path), limit)
	}
	return data, nil
}

func show(out io.Writer, v any) error {
	encoder := json.NewEncoder(out)
	return encoder.Encode(v)
}
