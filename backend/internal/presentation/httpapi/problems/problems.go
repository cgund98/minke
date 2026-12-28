// Package problems turns errors into the problem details of RFC 9457.
package problems

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/terminal"
	"github.com/cgund98/minke/backend/internal/domain/worktree"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
	"github.com/cgund98/minke/backend/internal/observability"
)

// known has the errors of the domain that a client can act on. The title is the
// same each time, and the error itself is the detail.
var known = []struct {
	err        error
	status     int
	typ, title string
}{
	{session.ErrNotFound, http.StatusNotFound, apiv1.TypeSessionNotFound, "Session not found"},
	{session.ErrDeleting, http.StatusConflict, apiv1.TypeSessionDeleting, "Session is being deleted"},
	{session.ErrNotCancelable, http.StatusConflict, apiv1.TypeDeletionNotCancelable, "Deletion cannot be canceled"},
	{agent.ErrNoSession, http.StatusNotFound, apiv1.TypeSessionNotFound, "Session not found"},
	{agent.ErrNoEntry, http.StatusNotFound, apiv1.TypeRowNotFound, "Chat row not found"},
	{agent.ErrNoIssue, http.StatusNotFound, apiv1.TypeIssueNotFound, "Issue not found"},
	{project.ErrNotFound, http.StatusNotFound, apiv1.TypeProjectNotFound, "Project not found"},
	{session.ErrOtherProject, http.StatusConflict, apiv1.TypeSessionProjectDiffers, "Session is in another project"},
	{session.ErrNameTaken, http.StatusConflict, apiv1.TypeSessionNameTaken, "Session name is taken"},
	{worktree.ErrBranchExists, http.StatusConflict, apiv1.TypeBranchExists, "Branch exists"},
	{worktree.ErrNoBaseBranch, http.StatusUnprocessableEntity, apiv1.TypeBaseBranchMissing, "Source branch is missing"},
	{worktree.ErrNoWorktree, http.StatusConflict, apiv1.TypeSessionHasNoWorktree, "Session has no worktree"},
	{session.ErrNeedsWorktree, http.StatusUnprocessableEntity, apiv1.TypeRuntimeNeedsWorktree, "Sandbox needs a worktree"},
	{worktree.ErrInUse, http.StatusConflict, apiv1.TypeWorktreeInUse, "Worktree is in use"},
	{branch.ErrBranchChanged, http.StatusConflict, apiv1.TypeBranchChanged, "Branch has changed"},
	{codereview.ErrReviewChanged, http.StatusConflict, apiv1.TypeCodeReviewChanged, "Code review has changed"},
	{codereview.ErrNoReview, http.StatusConflict, apiv1.TypeCodeReviewChanged, "Code review has changed"},
	{branch.ErrNoCommit, http.StatusNotFound, apiv1.TypeCommitNotFound, "Commit not found"},
	{worktree.ErrNotFound, http.StatusNotFound, apiv1.TypeSessionNotFound, "Session not found"},
	{worktree.ErrClosing, http.StatusServiceUnavailable, apiv1.TypeMinkeStopping, "Minke is stopping"},
	{project.ErrFolder, http.StatusUnprocessableEntity, apiv1.TypeFolderUnusable, "Folder cannot be used"},
	{agent.ErrMessageNotWaiting, http.StatusConflict, apiv1.TypeMessageNotWaiting, "Message is not waiting"},
	{chat.ErrMessageTooLarge, http.StatusRequestEntityTooLarge, apiv1.TypeMessageTooLarge, "Message is too large"},
	{attachment.ErrNotFound, http.StatusNotFound, apiv1.TypeAttachmentNotFound, "Attachment not found"},
	{session.ErrNoSuchSkill, http.StatusNotFound, apiv1.TypeSkillNotFound, "Skill not found"},
	{worktreefiles.ErrNoPicture, http.StatusNotFound, apiv1.TypePictureNotFound, "Picture not found"},
	{attachment.ErrTooLarge, http.StatusRequestEntityTooLarge, apiv1.TypeAttachmentTooLarge, "Attachment is too large"},
	{agent.ErrOutboxFull, http.StatusTooManyRequests, apiv1.TypeOutboxFull, "Too many messages wait"},
	{agent.ErrRequestGone, http.StatusGone, apiv1.TypeRequestGone, "Request is gone"},
	{agent.ErrNotInstalled, http.StatusBadGateway, apiv1.TypeAgentGaveNoAnswer, "Agent gave no answer"},
	{agent.ErrSandboxStopped, http.StatusConflict, apiv1.TypeSandboxCommandReplaced, "Sandbox got a later command"},
	{agent.ErrSandboxUnavailable, http.StatusServiceUnavailable, apiv1.TypeSandboxUnavailable, "Sandboxes are unavailable"},
	{agent.ErrBranchChanged, http.StatusConflict, apiv1.TypeChatBranchChanged, "Chat went on from an earlier point"},
	{sandbox.ErrDeleting, http.StatusConflict, apiv1.TypeSandboxDeleting, "Sandbox is being deleted"},
	{sandbox.ErrReplaced, http.StatusConflict, apiv1.TypeSandboxCommandReplaced, "Sandbox got a later command"},
	{sandbox.ErrUnavailable, http.StatusServiceUnavailable, apiv1.TypeSandboxUnavailable, "Sandboxes are unavailable"},
	{sandbox.ErrNotOpen, http.StatusConflict, apiv1.TypeSandboxNotRunning, "Sandbox is not running"},
	{sandbox.ErrNotRunning, http.StatusConflict, apiv1.TypeSandboxNotRunning, "Sandbox is not running"},
	{sandbox.ErrNoRecord, http.StatusConflict, apiv1.TypeSandboxNotRunning, "Sandbox is not running"},
	{terminal.ErrTooMany, http.StatusConflict, apiv1.TypeTooManyTerminals, "Too many terminals"},
	{sandbox.ErrInputNotRead, http.StatusConflict, apiv1.TypeInputNotRead, "Input not read"},
	{sandbox.ErrEarlierInputNotRead, http.StatusConflict, apiv1.TypeEarlierInputNotRead, "Earlier input not read"},
	{terminal.ErrNoShell, http.StatusNotFound, apiv1.TypeShellNotFound, "Shell not found"},
	{terminal.ErrClosing, http.StatusServiceUnavailable, apiv1.TypeMinkeStopping, "Minke is stopping"},
	{sandboxconfig.ErrInvalid, http.StatusUnprocessableEntity, apiv1.TypeSandboxConfigInvalid, "Sandbox settings are not valid"},
	{sandboxconfig.ErrNotApproved, http.StatusConflict, apiv1.TypeSandboxConfigUnapproved, "Sandbox settings are not approved"},
	{sandboxconfig.ErrChanged, http.StatusConflict, apiv1.TypeSandboxConfigChanged, "Sandbox settings have changed"},
	{agent.ErrClosing, http.StatusServiceUnavailable, apiv1.TypeMinkeStopping, "Minke is stopping"},
	{sandbox.ErrClosing, http.StatusServiceUnavailable, apiv1.TypeMinkeStopping, "Minke is stopping"},
}

// From returns the problem for err, or nil when err is nil. What nobody foresaw is
// logged, and the client learns no details.
func From(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var earlier *agent.AlreadyAnsweredError
	if errors.As(err, &earlier) {
		return &huma.ErrorModel{
			Type: apiv1.TypeRequestAlreadyAnswered, Title: "Request was already answered",
			Status: http.StatusConflict, Detail: err.Error(),
			Errors: []*huma.ErrorDetail{{
				Message: "the answer that counted", Location: "body.decision", Value: string(earlier.Answer.Decision),
			}},
		}
	}
	var unusable *project.UnusableFolderError
	if errors.As(err, &unusable) && unusable.RepositoryFolder != "" {
		return &huma.ErrorModel{
			Type: apiv1.TypeRepositoryElsewhere, Title: "Repository is another folder",
			Status: http.StatusUnprocessableEntity, Detail: err.Error(),
			Errors: []*huma.ErrorDetail{{
				Message: "the folder to open instead", Location: "body.folder", Value: unusable.RepositoryFolder,
			}},
		}
	}
	var badName *session.NameError
	if errors.As(err, &badName) {
		return &huma.ErrorModel{
			Type: apiv1.TypeSessionNameUnusable, Title: "Session name cannot be used",
			Status: http.StatusUnprocessableEntity, Detail: err.Error(),
		}
	}
	var losses *worktree.LossesError
	if errors.As(err, &losses) {
		return &huma.ErrorModel{
			Type: apiv1.TypeWorktreeHasChanges, Title: "Worktree has changes",
			Status: http.StatusConflict, Detail: err.Error(),
			Errors: []*huma.ErrorDetail{
				{Message: "files that are not committed", Location: "files", Value: losses.Losses.Files},
				{Message: "commits that no branch holds", Location: "commits", Value: losses.Losses.Commits},
			},
		}
	}
	var condition *worktree.ConditionError
	if errors.As(err, &condition) {
		return &huma.ErrorModel{
			Type: apiv1.TypeWorktreeNotReady, Title: "Worktree cannot be used",
			Status: http.StatusConflict, Detail: err.Error(),
		}
	}
	var noAnswer *agent.AnswerError
	if errors.As(err, &noAnswer) {
		return &huma.ErrorModel{
			Type: apiv1.TypeAgentGaveNoAnswer, Title: "Agent gave no answer",
			Status: http.StatusBadGateway, Detail: noAnswer.Message,
		}
	}
	var notSwitched *session.SwitchError
	var notStarted *sandbox.Failure
	if errors.As(err, &notSwitched) && errors.As(err, &notStarted) {
		return &huma.ErrorModel{
			Type: apiv1.TypeSandboxNotChanged, Title: "Session keeps its sandbox",
			Status: http.StatusBadGateway, Detail: err.Error(),
		}
	}
	if errors.As(err, &notStarted) {
		return &huma.ErrorModel{
			Type: apiv1.TypeAgentGaveNoAnswer, Title: "Agent gave no answer",
			Status: http.StatusBadGateway, Detail: "the sandbox did not start: " + notStarted.Message,
		}
	}
	var impossible *branch.ImpossibleError
	if errors.As(err, &impossible) {
		return &huma.ErrorModel{
			Type: apiv1.TypeBranchStepImpossible, Title: "Step does not fit the branch",
			Status: http.StatusConflict, Detail: err.Error(),
		}
	}
	var unavailable *codereview.UnavailableError
	if errors.As(err, &unavailable) {
		return &huma.ErrorModel{
			Type: apiv1.TypeReviewHostUnavailable, Title: "Review host is unavailable",
			Status: http.StatusServiceUnavailable, Detail: unavailable.Hint,
		}
	}
	var hostRefused *codereview.RefusedError
	if errors.As(err, &hostRefused) {
		return &huma.ErrorModel{
			Type: apiv1.TypeReviewHostRefused, Title: "Review host refused",
			Status: http.StatusConflict, Detail: hostRefused.Message,
		}
	}
	var badSetting *sandboxconfig.InvalidError
	if errors.As(err, &badSetting) && badSetting.Location != "" {
		return &huma.ErrorModel{
			Type: apiv1.TypeSandboxConfigInvalid, Title: "Sandbox settings are not valid",
			Status: http.StatusUnprocessableEntity, Detail: err.Error(),
			Errors: []*huma.ErrorDetail{{Message: badSetting.Message, Location: "body.settings." + badSetting.Location}},
		}
	}
	if errors.As(err, &badSetting) && badSetting.Setting == sandboxconfig.SettingHostClaudePath {
		return &huma.ErrorModel{
			Type: apiv1.TypeSandboxConfigInvalid, Title: "Sandbox settings are not valid",
			Status: http.StatusUnprocessableEntity, Detail: err.Error(),
			Errors: []*huma.ErrorDetail{{Message: badSetting.Reason(), Location: "body.settings.hostClaudePath"}},
		}
	}
	var refused *worktree.RefusedError
	if errors.As(err, &refused) {
		return &huma.ErrorModel{
			Type: apiv1.TypeGitRefused, Title: "Git refused",
			Status: http.StatusConflict, Detail: refused.Text(),
		}
	}
	for _, k := range known {
		if errors.Is(err, k.err) {
			return &huma.ErrorModel{Type: k.typ, Title: k.title, Status: k.status, Detail: err.Error()}
		}
	}
	if errors.Is(err, session.ErrInvalidID) {
		return huma.Error422UnprocessableEntity(err.Error())
	}
	if errors.Is(err, attachment.ErrCutOff) {
		return huma.Error400BadRequest(attachment.ErrCutOff.Error())
	}
	if ctx.Err() != nil {
		return huma.Error503ServiceUnavailable("the request was given up")
	}
	observability.LoggerFromContext(ctx).ErrorContext(ctx, "request failed", "error", err)
	return huma.Error500InternalServerError("something went wrong; the log says what")
}

type instanceKey struct{}

// WithRequestID returns a context whose problems name the request, as its lines in
// the log do.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, instanceKey{}, "urn:uuid:"+id)
}

// AddInstance is a huma.Transformer that lets a problem name its request.
func AddInstance(ctx huma.Context, _ string, body any) (any, error) {
	if problem, ok := body.(*huma.ErrorModel); ok {
		return withInstance(ctx.Context(), *problem), nil
	}
	return body, nil
}

func withInstance(ctx context.Context, problem huma.ErrorModel) *huma.ErrorModel {
	problem.Instance, _ = ctx.Value(instanceKey{}).(string)
	return &problem
}

// Write answers a request that does not reach a route.
func Write(w http.ResponseWriter, r *http.Request, status int, detail string) {
	body, err := json.Marshal(withInstance(r.Context(), huma.ErrorModel{
		Title: http.StatusText(status), Status: status, Detail: detail,
	}))
	if err != nil {
		panic(err) // It holds only strings and a number.
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // Fails only when the client is gone.
}
