package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Hosi121/rangle/motion"
	"github.com/Hosi121/rangle/motion/compare"
)

func compareMovements(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("compare", flag.ContinueOnError)
	text := flags.Bool("text", false, "a short summary for people instead of JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 2 {
		return errors.New("compare needs the movement of the teacher and that of the learner\n" + usage)
	}
	var both [2]*motion.Motion
	for i, path := range flags.Args() {
		data, err := read(path, motion.MaxMotionBytes)
		if err != nil {
			return err
		}
		if both[i], err = motion.Parse(data); err != nil {
			return err
		}
	}
	result, err := compare.Movements(both[0], both[1])
	if err != nil {
		return err
	}
	if !*text {
		return show(out, result)
	}
	_, err = io.WriteString(out, summary(result, both[0].FrameRate))
	return err
}

// summary says in words what the numbers of a comparison mean. Times are those
// of the teacher.
func summary(r *compare.Result, rate float64) string {
	var b strings.Builder
	at := func(frame int) float64 { return float64(frame) / rate }
	first, last := r.Matches[0][0], r.Matches[len(r.Matches)-1][0]
	fmt.Fprintf(&b, "compared: %.1f-%.1f s\n", at(first), at(last))
	for _, t := range r.Tempo {
		if t.Wait != 0 {
			fmt.Fprintf(&b, "%.1f s  waits %s\n", at(t.Teacher[0]), either(t.Wait, " ms longer", " ms less"))
			continue
		}
		fmt.Fprintf(&b, "%.1f-%.1f s  %s (limit %d %%)\n", at(t.Teacher[0]), at(t.Teacher[1]), either(t.Percent, "% faster", "% slower"), t.Limit)
	}
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "%.1f-%.1f s  %s\n", at(f.Teacher[0]), at(f.Teacher[1]), spoken(f.Limb))
		for _, d := range f.Differences {
			fmt.Fprintf(&b, "    %s %s\n", spoken(d.Joint), change(d))
		}
	}
	for _, note := range r.Notes {
		fmt.Fprintln(&b, compare.Reasons[note].English)
	}
	return b.String()
}

func change(d compare.Difference) string {
	switch d.Measure {
	case "height":
		return fmt.Sprintf("%s (limit %d cm)", either(tenth(d.Size), " cm higher", " cm lower"), tenth(d.Limit))
	case "bend":
		return fmt.Sprintf("%s (limit %d degrees)", either(d.Size, " degrees more bent", " degrees straighter"), d.Limit)
	case "turn":
		return fmt.Sprintf("turned %s (limit %d degrees)", either(d.Size, " degrees more to the left", " degrees more to the right"), d.Limit)
	}
	out, in := " cm further out", " cm further in"
	if d.Joint == "hips" || d.Joint == "head" || d.Joint == "nose" {
		out, in = " cm to the left", " cm to the right"
	}
	return fmt.Sprintf("%s, %s (limit %d cm)", either(tenth(d.Forward), " cm forward", " cm back"), either(tenth(d.Out), out, in), tenth(d.Limit))
}

func either(size int, positive, negative string) string {
	if size < 0 {
		return fmt.Sprint(-size, negative)
	}
	return fmt.Sprint(size, positive)
}

// tenth turns millimetres into centimetres, halves away from zero.
func tenth(mm int) int {
	if mm < 0 {
		return -tenth(-mm)
	}
	return (mm + 5) / 10
}

func spoken(name string) string { return strings.ReplaceAll(name, "_", " ") }
