package events

import "github.com/cgund98/minke/backend/api/v1/sessions"

// WorktreeChangedPayload is what is now true about the worktree of the session that the
// event's subject names.
type WorktreeChangedPayload sessions.WorktreeStatus
