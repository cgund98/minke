// Package problems names the errors that a client can tell apart. Every error of
// the API is a problem as RFC 9457 defines it, sent as application/problem+json.
//
// A problem without a type is "about:blank": its status says all there is to know.
package problems

// documentation is the page that explains each type.
const documentation = "https://github.com/cgund98/minke/blob/main/docs/reference/problems.md#"

// The types of problems. They are identifiers: they never change, also when the
// page moves.
const (
	TypeSessionNotFound        = documentation + "session-not-found"
	TypeRowNotFound            = documentation + "row-not-found"
	TypeIssueNotFound          = documentation + "issue-not-found"
	TypeProjectNotFound        = documentation + "project-not-found"
	TypeSessionProjectDiffers  = documentation + "session-project-differs"
	TypeSessionNameTaken       = documentation + "session-name-taken"
	TypeSessionNameUnusable    = documentation + "session-name-unusable"
	TypeFolderUnusable         = documentation + "folder-unusable"
	TypeRepositoryElsewhere    = documentation + "repository-elsewhere"
	TypeMessageNotWaiting      = documentation + "message-not-waiting"
	TypeMessageTooLarge        = documentation + "message-too-large"
	TypeOutboxFull             = documentation + "outbox-full"
	TypeRequestAlreadyAnswered = documentation + "request-already-answered"
	TypeRequestGone            = documentation + "request-gone"
	TypeAgentNotIdle           = documentation + "agent-not-idle"
	TypeChatBranchChanged      = documentation + "chat-branch-changed"
	TypeSandboxDeleting        = documentation + "sandbox-deleting"
	TypeSandboxCommandReplaced = documentation + "sandbox-command-replaced"
	TypeSandboxUnavailable     = documentation + "sandbox-unavailable"
	TypeMinkeStopping          = documentation + "minke-stopping"
)
