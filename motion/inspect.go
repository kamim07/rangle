package motion

// Parse reads a movement in either of its two forms.
func Parse(data []byte) (*Motion, error) {
	if m, err := ParseMotion(data); err == nil {
		return m, nil
	}
	return ParseCompact(data)
}

// Inspect says what a track or a movement holds, without its coordinates. The
// result is meant to be shown or written as JSON.
func Inspect(data []byte) (map[string]any, error) {
	if t, err := ParseTrack(data); err == nil {
		return map[string]any{"kind": "track", "bytes": len(data), "frames": len(t.Frames), "seconds": t.Frames[len(t.Frames)-1].Time - t.Frames[0].Time,
			"width": t.Width, "height": t.Height, "up": t.Up, "clock_sigma": t.ClockSigma, "first": t.Frames[0].Time}, nil
	}
	m, err := Parse(data)
	if err != nil {
		return nil, err
	}
	return map[string]any{"kind": "motion", "bytes": len(data), "frames": len(m.Frames), "seconds": m.Duration(), "frame_rate": m.FrameRate,
		"standard_body": m.Standard, "cameras": m.Cameras, "error_mm": m.ErrorMM, "measured_percent": m.MeasuredPercent}, nil
}
