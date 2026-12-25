package attachment

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/session"
)

const (
	one = "11111111-1111-4111-8111-11111111111a"
	two = "22222222-2222-4222-8222-222222222222"
)

type mockWorld struct{ mock.Mock }

func newMockWorld(t *testing.T) (*mockWorld, *Service) {
	t.Helper()
	m := &mockWorld{}
	m.Test(t)
	t.Cleanup(func() { m.AssertExpectations(t) })
	return m, NewService(m, m, slog.New(slog.DiscardHandler))
}

func (m *mockWorld) CheckExists(_ context.Context, id string) error { return m.Called(id).Error(0) }

func (m *mockWorld) Find(sessionID, id string) (Attachment, error) {
	args := m.Called(sessionID, id)
	return args.Get(0).(Attachment), args.Error(1)
}

// Copy reads everything, and fails as a disk does.
func (m *mockWorld) Copy(sessionID, id, name string, content io.Reader) (Attachment, error) {
	args := m.Called(sessionID, id, name)
	if _, err := io.Copy(io.Discard, content); err != nil {
		return Attachment{}, errors.Join(errors.New("write"), err)
	}
	return args.Get(0).(Attachment), args.Error(1)
}

func (m *mockWorld) Read(sessionID, id string) (Attachment, filecontent.Content, error) {
	args := m.Called(sessionID, id)
	return args.Get(0).(Attachment), args.Get(1).(filecontent.Content), args.Error(2)
}

func (m *mockWorld) ReadPicture(sessionID, id string) ([]byte, error) {
	args := m.Called(sessionID, id)
	return []byte(args.String(0)), args.Error(1)
}

func (m *mockWorld) MarkSent(sessionID, id string) error     { return m.Called(sessionID, id).Error(0) }
func (m *mockWorld) DeleteUnsent(sessionID, id string) error { return m.Called(sessionID, id).Error(0) }
func (m *mockWorld) DeleteAll(sessionID string) error        { return m.Called(sessionID).Error(0) }
func (m *mockWorld) DeleteOldUnsent(before time.Time) error  { return m.Called(before).Error(0) }

// zeros never ends.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }

func TestCopy(t *testing.T) {
	copied := Attachment{ID: one, Name: "a b"}
	for name, test := range map[string]struct {
		content io.Reader
		want    error
	}{
		"complete":            {strings.NewReader("x"), nil},
		"as large as may be":  {io.LimitReader(zeros{}, MaxBytes), nil},
		"one byte too large":  {io.LimitReader(zeros{}, MaxBytes+1), ErrTooLarge},
		"cut off on the way":  {iotest.ErrReader(io.ErrUnexpectedEOF), ErrCutOff},
		"cut off with a rest": {io.MultiReader(strings.NewReader("x"), iotest.ErrReader(errors.New("gone"))), ErrCutOff},
	} {
		t.Run(name, func(t *testing.T) {
			world, service := newMockWorld(t)
			world.On("CheckExists", "s1").Return(nil)
			world.On("Find", "s1", one).Return(Attachment{}, ErrNotFound).Once()
			world.On("Copy", "s1", one, "a b").Return(copied, nil).Once()
			got, err := service.Copy(t.Context(), "s1", strings.ToUpper(one), "a\u202fb", test.content)
			require.ErrorIs(t, err, test.want)
			if test.want == nil {
				assert.Equal(t, copied, got)
			}
		})
	}
	t.Run("again", func(t *testing.T) {
		world, service := newMockWorld(t)
		world.On("CheckExists", "s1").Return(nil)
		world.On("Find", "s1", one).Return(copied, nil).Once()
		got, err := service.Copy(t.Context(), "s1", one, "other", iotest.ErrReader(errors.New("not read")))
		require.NoError(t, err)
		assert.Equal(t, copied, got)
	})
	t.Run("while the session is deleted", func(t *testing.T) {
		world, service := newMockWorld(t)
		world.On("CheckExists", "s1").Return(nil).Once()
		world.On("Find", "s1", one).Return(Attachment{}, ErrNotFound).Once()
		world.On("Copy", "s1", one, "a").Return(copied, nil).Once()
		world.On("CheckExists", "s1").Return(session.ErrNotFound).Once()
		world.On("DeleteAll", "s1").Return(nil).Once()
		_, err := service.Copy(t.Context(), "s1", one, "a", strings.NewReader("x"))
		require.ErrorIs(t, err, session.ErrNotFound)
	})
	t.Run("when a deletion begins, which can be canceled", func(t *testing.T) {
		world, service := newMockWorld(t)
		world.On("CheckExists", "s1").Return(nil).Once()
		world.On("Find", "s1", one).Return(Attachment{}, ErrNotFound).Once()
		world.On("Copy", "s1", one, "a").Return(copied, nil).Once()
		world.On("CheckExists", "s1").Return(session.ErrDeleting).Once()
		world.On("DeleteUnsent", "s1", one).Return(nil).Once()
		_, err := service.Copy(t.Context(), "s1", one, "a", strings.NewReader("x"))
		require.ErrorIs(t, err, session.ErrDeleting)
		world.AssertNotCalled(t, "DeleteAll", mock.Anything)
	})
	t.Run("while the database closes", func(t *testing.T) {
		world, service := newMockWorld(t)
		closed := errors.New("database is closed")
		world.On("CheckExists", "s1").Return(nil).Once()
		world.On("Find", "s1", one).Return(Attachment{}, ErrNotFound).Once()
		world.On("Copy", "s1", one, "a").Return(copied, nil).Once()
		world.On("CheckExists", "s1").Return(closed).Once()
		_, err := service.Copy(t.Context(), "s1", one, "a", strings.NewReader("x"))
		require.ErrorIs(t, err, closed)
		world.AssertNotCalled(t, "DeleteAll", mock.Anything)
	})
}

func TestSend(t *testing.T) {
	first, second := Attachment{ID: one}, Attachment{ID: two}
	world, service := newMockWorld(t)
	world.On("Find", "s1", one).Return(first, nil)
	world.On("Find", "s1", two).Return(Attachment{}, ErrNotFound).Once()
	_, err := service.Send("s1", []string{one, two})
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorContains(t, err, two)
	world.AssertNotCalled(t, "MarkSent", mock.Anything, mock.Anything)

	world.On("Find", "s1", two).Return(second, nil)
	world.On("MarkSent", "s1", two).Return(nil).Once()
	world.On("MarkSent", "s1", one).Return(nil).Once()
	sent, err := service.Send("s1", []string{two, strings.ToUpper(one), one})
	require.NoError(t, err)
	assert.Equal(t, []Attachment{second, first}, sent)
}

func TestReadsNothingOfAnUnknownSession(t *testing.T) {
	world, service := newMockWorld(t)
	world.On("CheckExists", "../s1").Return(session.ErrNotFound)
	_, _, err := service.Read(t.Context(), "../s1", one)
	require.ErrorIs(t, err, session.ErrNotFound)
	_, err = service.Picture(t.Context(), "../s1", one)
	require.ErrorIs(t, err, session.ErrNotFound)
}

func TestIDIsNoPath(t *testing.T) {
	world, service := newMockWorld(t)
	world.On("CheckExists", "s1").Return(nil)
	for _, id := range []string{"", "..", "../" + one, one + "/..", one + "\n"} {
		_, err := service.Copy(t.Context(), "s1", id, "a", strings.NewReader(""))
		require.ErrorIs(t, err, ErrNotFound, "%q", id)
		_, err = service.Send("s1", []string{id})
		require.ErrorIs(t, err, ErrNotFound, "%q", id)
		require.ErrorIs(t, service.Remove(t.Context(), "s1", id), ErrNotFound, "%q", id)
	}
}
