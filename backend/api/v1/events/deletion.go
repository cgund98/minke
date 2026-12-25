package events

import "github.com/cgund98/minke/backend/api/v1/sessions"

// DeletionChangedPayload is what is now true about the deletion of the session that the
// event's subject names. No event tells the end: the session leaves the overview.
type DeletionChangedPayload struct {
	Deletion *sessions.Deletion `json:"deletion,omitempty" doc:"Missing once it was canceled"`
}
