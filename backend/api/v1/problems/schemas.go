// Package problems names the errors that a client can tell apart. Every error of
// the API is a problem as RFC 9457 defines it, sent as application/problem+json.
//
// A problem without a type is "about:blank": its status says all there is to know.
package problems

// documentation is the page that explains each type.
const documentation = "https://github.com/cgund98/minke/blob/main/docs/reference/api/problems.md#"

// The types of problems. They are identifiers: they never change, also when the
// page moves.
const (
	TypeSessionNotFound         = documentation + "session-not-found"
	TypeRowNotFound             = documentation + "row-not-found"
	TypeIssueNotFound           = documentation + "issue-not-found"
	TypeProjectNotFound         = documentation + "project-not-found"
	TypeSessionDeleting         = documentation + "session-deleting"
	TypeDeletionNotCancelable   = documentation + "deletion-not-cancelable"
	TypeSessionProjectDiffers   = documentation + "session-project-differs"
	TypeSessionNameTaken        = documentation + "session-name-taken"
	TypeSessionNameUnusable     = documentation + "session-name-unusable"
	TypeBranchExists            = documentation + "branch-exists"
	TypeBaseBranchMissing       = documentation + "base-branch-missing"
	TypeWorktreeHasChanges      = documentation + "worktree-has-changes"
	TypeWorktreeNotReady        = documentation + "worktree-not-ready"
	TypeSessionHasNoWorktree    = documentation + "session-has-no-worktree"
	TypeRuntimeNeedsWorktree    = documentation + "runtime-needs-worktree"
	TypeWorktreeInUse           = documentation + "worktree-in-use"
	TypeBranchChanged           = documentation + "branch-changed"
	TypeBranchStepImpossible    = documentation + "branch-step-impossible"
	TypeCodeReviewChanged       = documentation + "code-review-changed"
	TypeReviewHostRefused       = documentation + "review-host-refused"
	TypeReviewHostUnavailable   = documentation + "review-host-unavailable"
	TypeCommitNotFound          = documentation + "commit-not-found"
	TypeGitRefused              = documentation + "git-refused"
	TypeFolderUnusable          = documentation + "folder-unusable"
	TypeRepositoryElsewhere     = documentation + "repository-elsewhere"
	TypeMessageNotWaiting       = documentation + "message-not-waiting"
	TypeMessageTooLarge         = documentation + "message-too-large"
	TypeAttachmentNotFound      = documentation + "attachment-not-found"
	TypeSkillNotFound           = documentation + "skill-not-found"
	TypePictureNotFound         = documentation + "picture-not-found"
	TypeAttachmentTooLarge      = documentation + "attachment-too-large"
	TypeOutboxFull              = documentation + "outbox-full"
	TypeRequestAlreadyAnswered  = documentation + "request-already-answered"
	TypeRequestGone             = documentation + "request-gone"
	TypeAgentGaveNoAnswer       = documentation + "agent-gave-no-answer"
	TypeChatBranchChanged       = documentation + "chat-branch-changed"
	TypeSandboxDeleting         = documentation + "sandbox-deleting"
	TypeSandboxCommandReplaced  = documentation + "sandbox-command-replaced"
	TypeSandboxUnavailable      = documentation + "sandbox-unavailable"
	TypeSandboxNotChanged       = documentation + "sandbox-not-changed"
	TypeSandboxNotRunning       = documentation + "sandbox-not-running"
	TypeTooManyTerminals        = documentation + "too-many-terminals"
	TypeInputNotRead            = documentation + "input-not-read"
	TypeEarlierInputNotRead     = documentation + "earlier-input-not-read"
	TypeShellNotFound           = documentation + "shell-not-found"
	TypeSandboxConfigInvalid    = documentation + "sandbox-config-invalid"
	TypeSandboxConfigUnapproved = documentation + "sandbox-config-not-approved"
	TypeSandboxConfigChanged    = documentation + "sandbox-config-changed"
	TypeMinkeStopping           = documentation + "minke-stopping"
)
