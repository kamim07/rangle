package takes

// refusal is an answer the caller can act on. Every other error means that this
// service failed, and is logged instead of shown.
type refusal struct {
	status  int
	code    string
	reason  string // a key of motion.Reasons, for pages in other languages
	message string // Japanese and shown as it is; only the solver has one
	retry   int    // seconds
}

func (r refusal) Error() string { return r.code }

var (
	// ErrNotFound is the one answer for everything that does not work any more,
	// whatever the reason was.
	ErrNotFound error = refusal{status: 404, code: "not_found"}
	// ErrExists is returned by a Store that already has, or had, this take.
	ErrExists error = refusal{status: 409, code: "already_stored"}

	errInvalid         error = refusal{status: 400, code: "invalid_request"}
	errCursor          error = refusal{status: 400, code: "invalid_cursor"}
	errConsent         error = refusal{status: 400, code: "consent_required"}
	errGuardianConsent error = refusal{status: 400, code: "guardian_consent_required"}
	errTrack           error = refusal{status: 400, code: "invalid_track"}
	errOutside         error = refusal{status: 400, code: "track_outside_record"}
	errNobody          error = refusal{status: 401, code: "not_authenticated"}
	errDenied          error = refusal{status: 403, code: "publisher_access_denied"}
	errCrossOrigin     error = refusal{status: 403, code: "cross_origin_request"}
	errMethod          error = refusal{status: 405, code: "method_not_allowed"}
	errTracksMissing   error = refusal{status: 409, code: "tracks_missing"}
	errNotSolved       error = refusal{status: 409, code: "not_solved"}
	errSolved          error = refusal{status: 409, code: "record_solved"}
	errRunning         error = refusal{status: 409, code: "record_running"}
	errSessionEnding   error = refusal{status: 409, code: "session_ending"}
	errSessionFull     error = refusal{status: 409, code: "session_full"}
	errGuardianLink    error = refusal{status: 409, code: "guardian_link_required"}
	errViewerLimit     error = refusal{status: 409, code: "viewer_limit"}
	errNoteLimit       error = refusal{status: 409, code: "note_limit"}
	errTooLarge        error = refusal{status: 413, code: "too_large"}
	errNotJSON         error = refusal{status: 415, code: "json_required"}
	errNotTrack        error = refusal{status: 415, code: "track_required"}
	errRate            error = refusal{status: 429, code: "rate_limited", retry: 2}
	errBusy            error = refusal{status: 503, code: "busy", retry: 2}
	errSessionLimit    error = refusal{status: 503, code: "session_limit", retry: 60}
	errUnavailable     error = refusal{status: 503, code: "service_unavailable"}

	errUnsolvable error = refusal{status: 422, code: "solve_failed", message: "動きを計算できませんでした。もう一度撮り直してください"}
)
