package events

import "github.com/cgund98/minke/backend/api/v1/sessions"

// SandboxChangedPayload is what is now true about the sandbox of the session that the
// event's subject names.
type SandboxChangedPayload sessions.SandboxState
