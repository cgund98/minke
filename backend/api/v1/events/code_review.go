package events

import "github.com/cgund98/minke/backend/api/v1/sessions"

// CodeReviewChangedPayload is what is now true about the code review of the session that
// the event's subject names. Read it again to get the rest.
type CodeReviewChangedPayload struct {
	CodeReview *sessions.CodeReviewSummary `json:"codeReview,omitempty" doc:"Missing when there is none"`
}
