package problems

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiv1 "github.com/cgund98/minke/backend/api/v1/problems"
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/observability"
)

func problem(t *testing.T, err error) *huma.ErrorModel {
	t.Helper()
	var model *huma.ErrorModel
	require.ErrorAs(t, err, &model)
	return model
}

func TestFrom(t *testing.T) {
	require.NoError(t, From(t.Context(), nil))

	got := problem(t, From(t.Context(), &project.UnusableFolderError{Message: "It is a file."}))
	assert.Equal(t, &huma.ErrorModel{
		Type: apiv1.TypeFolderUnusable, Title: "Folder cannot be used", Status: http.StatusUnprocessableEntity,
		Detail: "It is a file.",
	}, got)

	got = problem(t, From(t.Context(), &project.UnusableFolderError{Message: "src is inside app.", RepositoryFolder: "/app"}))
	assert.Equal(t, apiv1.TypeRepositoryElsewhere, got.Type)
	assert.Equal(t, "/app", got.Errors[0].Value)

	got = problem(t, From(t.Context(), &agent.AlreadyAnsweredError{Answer: agent.Answer{Decision: agent.DecisionDeny}}))
	assert.Equal(t, apiv1.TypeRequestAlreadyAnswered, got.Type)
	assert.Equal(t, "deny", got.Errors[0].Value)
}

func TestFromHidesWhatNobodyForesaw(t *testing.T) {
	var log bytes.Buffer
	ctx := observability.SetLoggerOnContext(t.Context(), slog.New(slog.NewTextHandler(&log, nil)))

	got := problem(t, From(ctx, fmt.Errorf("the inner workings")))

	assert.Equal(t, http.StatusInternalServerError, got.Status)
	assert.NotContains(t, got.Detail, "inner workings")
	assert.Contains(t, log.String(), "inner workings")

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	assert.Equal(t, http.StatusServiceUnavailable, problem(t, From(canceled, context.Canceled)).Status)
}

// Each type leads to its section on the page.
func TestEveryTypeIsExplained(t *testing.T) {
	page, err := os.ReadFile("../../../../../docs/reference/api/problems.md")
	require.NoError(t, err)
	for _, k := range known {
		_, section, _ := strings.Cut(k.typ, "#")
		assert.Contains(t, string(page), "\n### "+section+"\n")
	}
	_, section, _ := strings.Cut(apiv1.TypeRequestAlreadyAnswered, "#")
	assert.Contains(t, string(page), "\n### "+section+"\n")
}
