package api

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/attachments"
	"github.com/cgund98/minke/backend/api/v1/chat"
	"github.com/cgund98/minke/backend/api/v1/problems"
)

const maxAttachment = 100 << 20

// attach copies a file as a window does: the body is the file.
func (s *server) attach(t *testing.T, session, id, name string, content io.Reader) response {
	t.Helper()
	path := "http://" + s.addr + session + "/attachments/" + id + "?" + url.Values{"name": {name}}.Encode()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, path, content)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "image/png")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return response{status: res.StatusCode, header: res.Header, body: body}
}

func aPicture(t *testing.T) []byte {
	t.Helper()
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 4, 3))))
	return picture.Bytes()
}

func TestSendsAttachments(t *testing.T) {
	t.Parallel()
	appPath := t.TempDir()
	s := startServerIn(t, appPath)
	folder := s.addSession(t, newRepository(t))
	w := s.openWindow(t)

	pictureID, tableID := uuid.NewString(), uuid.NewString()
	picture := decode[attachments.Attachment](t, s.attach(t, session, pictureID, "At 3\u202fPM.png", bytes.NewReader(aPicture(t))), http.StatusOK)
	assert.Equal(t, attachments.Attachment{ID: pictureID, Name: "At 3 PM.png", Kind: "image", Width: 4, Height: 3, Path: picture.Path}, picture)
	again := decode[attachments.Attachment](t, s.attach(t, session, pictureID, "x", strings.NewReader("y")), http.StatusOK)
	assert.Equal(t, picture, again)
	table := decode[attachments.Attachment](t, s.attach(t, session, tableID, "private.csv", strings.NewReader("a,b")), http.StatusOK)
	assert.Equal(t, "file", table.Kind)
	content := func(id string) response {
		return s.do(t, http.MethodGet, session+"/attachments/"+id+"/picture", nil, nil)
	}
	requireProblem(t, content(tableID), http.StatusNotFound, problems.TypeAttachmentNotFound)
	seen := content(pictureID)
	require.Equal(t, http.StatusOK, seen.status)
	assert.Equal(t, aPicture(t), seen.body)
	assert.Equal(t, "image/png", seen.header.Get("Content-Type"))
	assert.Equal(t, "nosniff", seen.header.Get("X-Content-Type-Options"))
	assert.NoFileExists(t, table.Path, "it is not sent")
	read := func(id string) attachments.AttachmentContent {
		return decode[attachments.AttachmentContent](t, s.do(t, http.MethodGet, session+"/attachments/"+id, nil, nil), http.StatusOK)
	}
	assert.Equal(t, "a,b", read(tableID).Content.Text)
	assert.Equal(t, picture, read(pictureID).Attachment)
	assert.Equal(t, "image", read(pictureID).Content.Kind)

	// The agent can read them where the message says, in the order they were attached.
	message := session + "/messages/" + uuid.NewString()
	draft := chat.MessageDraft{Attachments: []string{tableID, strings.ToUpper(pictureID)}}
	for range 2 {
		res := s.do(t, http.MethodPut, message, draft, nil)
		require.Equal(t, http.StatusAccepted, res.status, string(res.body))
	}
	sent, err := os.ReadFile(table.Path)
	require.NoError(t, err)
	assert.Equal(t, "a,b", string(sent))
	assert.Equal(t, seen.body, content(pictureID).body, "sent ones too")
	shown := func() []attachments.Attachment {
		for _, row := range w.rows {
			if row.Item != nil && row.Item.Kind == "user" && row.Item.Delivery == "" {
				assert.Empty(t, row.Item.Message.Text)
				return row.Item.Message.Attachments
			}
		}
		return nil
	}
	w.until(func(head chat.ChatHead) bool { return head.Status == "idle" && shown() != nil })
	assert.Equal(t, []attachments.Attachment{table, picture}, shown(), "read back from the transcript")
	assert.Empty(t, askGit(t, folder, "status", "--porcelain"))

	// Only what was not sent can be removed.
	assert.Equal(t, http.StatusNoContent, s.do(t, http.MethodDelete, session+"/attachments/"+tableID, nil, nil).status)
	assert.FileExists(t, table.Path)
	unsentID := uuid.NewString()
	require.Equal(t, http.StatusOK, s.attach(t, session, unsentID, "x", strings.NewReader("")).status)
	assert.Equal(t, http.StatusNoContent, s.do(t, http.MethodDelete, session+"/attachments/"+unsentID, nil, nil).status)
	res := s.do(t, http.MethodPut, session+"/messages/"+uuid.NewString(), chat.MessageDraft{Attachments: []string{unsentID}}, nil)
	requireProblem(t, res, http.StatusNotFound, problems.TypeAttachmentNotFound)
	assert.NotContains(t, s.log(t), "private.csv", "the log does not say what people attach")

	require.Equal(t, http.StatusAccepted, s.do(t, http.MethodDelete, session+"?worktree=discard", nil, nil).status)
	sessionFolder := filepath.Join(appPath, "sessions/s1")
	require.Eventually(t, func() bool {
		_, sentErr := os.Stat(filepath.Join(sessionFolder, "attachments"))
		_, unsentErr := os.Stat(filepath.Join(sessionFolder, "uploads"))
		return os.IsNotExist(sentErr) && os.IsNotExist(unsentErr)
	}, 10*time.Second, 20*time.Millisecond)
	s.untilGone(t)
	requireProblem(t, s.attach(t, session, uuid.NewString(), "x", strings.NewReader("x")), http.StatusNotFound, problems.TypeSessionNotFound)
}

func TestRefusesAttachments(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))

	// A reader without a length, as nothing may trust one.
	tooLarge := io.LimitReader(zeros{}, maxAttachment+1)
	requireProblem(t, s.attach(t, session, uuid.NewString(), "x", tooLarge), http.StatusRequestEntityTooLarge, problems.TypeAttachmentTooLarge)
	whole := s.attach(t, session, uuid.NewString(), "x", io.LimitReader(zeros{}, maxAttachment))
	require.Equal(t, http.StatusOK, whole.status, string(whole.body))

	// An ID counts only in its own session, and a session's ID is no path.
	attached := uuid.NewString()
	require.Equal(t, http.StatusOK, s.attach(t, session, attached, "x.png", bytes.NewReader(aPicture(t))).status)
	for _, what := range []string{"", "/picture"} {
		get := func(session string) response {
			return s.do(t, http.MethodGet, "/api/v1/sessions/"+session+"/attachments/"+attached+what, nil, nil)
		}
		require.Equal(t, http.StatusOK, get("s1").status)
		requireProblem(t, get("other"), http.StatusNotFound, problems.TypeSessionNotFound)
		assert.Equal(t, http.StatusUnprocessableEntity, get("..%2fsessions%2fs1").status)
	}

	unknown := "/api/v1/sessions/other"
	requireProblem(t, s.attach(t, unknown, uuid.NewString(), "x", strings.NewReader("x")), http.StatusNotFound, problems.TypeSessionNotFound)
	assert.Equal(t, http.StatusUnprocessableEntity, s.attach(t, session, "no-uuid", "x", strings.NewReader("x")).status)
	assert.Equal(t, http.StatusUnprocessableEntity, s.attach(t, session, uuid.NewString(), "", strings.NewReader("x")).status)
	res := s.do(t, http.MethodPut, session+"/messages/"+uuid.NewString(), chat.MessageDraft{Text: "x", Attachments: []string{"/etc/passwd"}}, nil)
	requireProblem(t, res, http.StatusNotFound, problems.TypeAttachmentNotFound)
}

// zeros never ends.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }

// A client that sends nothing more does not hold up the end of Minke.
func TestStuckAttachment(t *testing.T) {
	t.Parallel()
	s := startServer(t)
	s.addSession(t, newRepository(t))
	stuck, _ := io.Pipe()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, "http://"+s.addr+session+"/attachments/"+uuid.NewString()+"?name=x",
		io.MultiReader(strings.NewReader("begun"), stuck))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		if res, err := http.DefaultClient.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}()
	uploads := filepath.Join(filepath.Dir(s.defaultsFile), "sessions/s1/uploads/*.partial/x")
	require.Eventually(t, func() bool { found, _ := filepath.Glob(uploads); return len(found) == 1 }, 5*time.Second, 10*time.Millisecond)
	begin := time.Now()
	s.send(t, `{"event":"shutdown"}`)
	s.waitForCleanExit(t)
	<-ended
	assert.Less(t, time.Since(begin), 3*time.Second)
	found, _ := filepath.Glob(uploads)
	assert.Empty(t, found)
	assert.NotContains(t, s.log(t), "level=ERROR")
}
