package api

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/files"
	"github.com/cgund98/minke/backend/api/v1/problems"
)

func (s *server) file(t *testing.T, path, unless string) response {
	t.Helper()
	query := url.Values{"path": {path}, "unless": {unless}}
	return s.do(t, http.MethodGet, session+"/files/content?"+query.Encode(), nil, nil)
}

func TestFollowsAFile(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder := s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")

	missing := decode[files.FileContent](t, s.file(t, "docs/a.md", ""), http.StatusOK)
	assert.Equal(t, "missing", missing.Kind)
	writeFile(t, folder, "docs/a.md", "# One\n")
	first := decode[files.FileContent](t, s.file(t, "docs/a.md", missing.Version), http.StatusOK)
	assert.Equal(t, "# One\n", first.Text)

	writeFile(t, folder, "docs/a.md", "# One\n") // Saved without a change.
	same := s.file(t, "docs/a.md", first.Version)
	require.Equal(t, http.StatusNoContent, same.status)
	assert.Empty(t, same.body)
	assert.NotContains(t, s.log(t), "status=204", "a window asks every few seconds")

	writeFile(t, folder, "docs/a.md", "# Two\n")
	second := decode[files.FileContent](t, s.file(t, "docs/a.md", first.Version), http.StatusOK)
	assert.Equal(t, "# Two\n", second.Text)
	assert.NotContains(t, s.log(t), "a.md", "the log does not say what people read")
	outside := decode[files.FileContent](t, s.file(t, "../../../.git/config", ""), http.StatusOK)
	assert.Equal(t, "unreadable", outside.Kind)
	assert.NotEmpty(t, outside.Reason)
}

func TestReadsAPicture(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder := s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")
	picture := func(path string) response {
		return s.do(t, http.MethodGet, session+"/files/picture?"+url.Values{"path": {path}}.Encode(), nil, nil)
	}
	requireProblem(t, picture("shots/private.png"), http.StatusNotFound, problems.TypePictureNotFound)
	writeFile(t, folder, "shots/private.png", string(aPicture(t)))
	writeFile(t, folder, "page.png", "<script>alert(1)</script>")

	content := decode[files.FileContent](t, s.file(t, "shots/private.png", ""), http.StatusOK)
	assert.Equal(t, files.FileContent{Kind: "image", Width: 4, Height: 3, Version: content.Version}, content)
	seen := picture("shots/private.png")
	require.Equal(t, http.StatusOK, seen.status)
	assert.Equal(t, aPicture(t), seen.body)
	assert.Equal(t, "image/png", seen.header.Get("Content-Type"))
	assert.Equal(t, "nosniff", seen.header.Get("X-Content-Type-Options"))
	requireProblem(t, picture("page.png"), http.StatusNotFound, problems.TypePictureNotFound)
	requireProblem(t, picture("../../../shots/private.png"), http.StatusNotFound, problems.TypePictureNotFound)
	assert.NotContains(t, s.log(t), "private.png")
}

func TestListsAFolder(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	folder := s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")
	writeFile(t, folder, ".gitignore", "*.log\n")
	writeFile(t, folder, "src/a.ts", "a")
	writeFile(t, folder, "src/a.log", "a")

	list := func(name string) (names []string) {
		res := s.do(t, http.MethodGet, session+"/files?folder="+url.QueryEscape(name), nil, nil)
		for _, entry := range decode[files.FolderContent](t, res, http.StatusOK).Entries {
			names = append(names, entry.Name+strings.Repeat("/", map[bool]int{true: 1}[entry.IsFolder]))
		}
		return names
	}
	assert.Equal(t, []string{"src/", ".gitignore"}, list(""))
	assert.Equal(t, []string{"a.ts"}, list("src"))
	assert.Empty(t, list("gone"))
}

func TestFilesNeedAWorktree(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	requireProblem(t, s.file(t, "a.txt", ""), http.StatusNotFound, problems.TypeSessionNotFound)

	folder := s.addSession(t, newRepository(t))
	s.openWindow(t).untilCondition("ready")
	require.NoError(t, os.Rename(folder, filepath.Join(t.TempDir(), "moved")))
	requireProblem(t, s.file(t, "a.txt", ""), http.StatusConflict, problems.TypeWorktreeNotReady)
	requireProblem(t, s.do(t, http.MethodGet, session+"/files", nil, nil), http.StatusConflict, problems.TypeWorktreeNotReady)
}
