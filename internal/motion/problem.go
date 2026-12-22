package motion

// A Problem explains, to the person holding the phones, why a take cannot be
// used and what to change. Nothing is published when one is reported.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

const (
	CodeCameras  = "too_few_cameras"
	CodeOverlap  = "too_little_overlap"
	CodeParallax = "cameras_too_close"
	CodeGeometry = "geometry_not_found"
	CodeFit      = "views_disagree"
	CodeCoverage = "body_not_covered"
	CodeError    = "error_too_large"
)

func problem(code, message string) *Problem { return &Problem{Code: code, Message: message} }
