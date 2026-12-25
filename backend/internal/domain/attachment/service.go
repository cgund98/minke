package attachment

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cgund98/minke/backend/internal/domain/filecontent"
	"github.com/cgund98/minke/backend/internal/domain/session"
)

const (
	// MaxBytes is the size of the largest file that can be attached.
	MaxBytes = 100 << 20
	// keepUnsent is how long a file waits for its message. By then, the window that would
	// send it is gone.
	keepUnsent = 24 * time.Hour
)

// Errors of the Service.
var (
	ErrNotFound = errors.New("there is no such attachment")
	ErrTooLarge = fmt.Errorf("a file can have %d MB at most", MaxBytes>>20)
	ErrCutOff   = errors.New("the file did not arrive completely")
)

var validID = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// folderID returns the ID as the folder of the attachment is called. No other text ever
// becomes a part of a path.
func folderID(id string) (string, error) {
	id = strings.ToLower(id)
	if !validID.MatchString(id) {
		return "", ErrNotFound
	}
	return id, nil
}

// Sessions is the session.Service.
type Sessions interface {
	// CheckExists returns session.ErrNotFound, session.ErrDeleting for one that is being
	// deleted, and other errors when it cannot tell.
	CheckExists(ctx context.Context, id string) error
}

// Disk holds the copies. An attachment is either unsent or sent, and an agent in a
// sandbox sees only those that are sent.
type Disk interface {
	// Find returns ErrNotFound when there is none.
	Find(sessionID, id string) (Attachment, error)
	// Copy keeps an unsent attachment, or nothing when content fails. When the ID is
	// taken, it returns what is there.
	Copy(sessionID, id, name string, content io.Reader) (Attachment, error)
	Read(sessionID, id string) (Attachment, filecontent.Content, error)
	// ReadPicture returns ErrNotFound for what is no picture.
	ReadPicture(sessionID, id string) ([]byte, error)
	// MarkSent changes nothing for one that is sent already.
	MarkSent(sessionID, id string) error
	// DeleteUnsent changes nothing when there is none.
	DeleteUnsent(sessionID, id string) error
	DeleteAll(sessionID string) error
	// DeleteOldUnsent goes through all sessions, and also deletes copies that a crash cut
	// off.
	DeleteOldUnsent(before time.Time) error
}

// Service keeps the attachments of all sessions.
type Service struct {
	sessions Sessions
	disk     Disk
	logger   *slog.Logger
}

// NewService returns a Service.
func NewService(sessions Sessions, disk Disk, logger *slog.Logger) *Service {
	return &Service{sessions: sessions, disk: disk, logger: logger}
}

// Repair deletes what nobody will send any more.
func (s *Service) Repair() {
	if err := s.disk.DeleteOldUnsent(time.Now().Add(-keepUnsent)); err != nil {
		s.logger.Error("could not delete old attachments", "error", err)
	}
}

// Copy keeps a file for a message that will name its ID. The same ID again returns the
// first copy, so a client that heard no answer can try again.
func (s *Service) Copy(ctx context.Context, sessionID, id, name string, content io.Reader) (Attachment, error) {
	if err := s.sessions.CheckExists(ctx, sessionID); err != nil {
		return Attachment{}, err
	}
	id, err := folderID(id)
	if err != nil {
		return Attachment{}, err
	}
	if there, err := s.disk.Find(sessionID, id); !errors.Is(err, ErrNotFound) {
		return there, err
	}
	arriving := &arriving{content: content, left: MaxBytes}
	copied, err := s.disk.Copy(sessionID, id, cleanName(name), arriving)
	if arriving.err != nil {
		return Attachment{}, arriving.err
	}
	if err != nil {
		return Attachment{}, err
	}
	// It may have been deleted meanwhile, and then this made its folder again.
	err = s.sessions.CheckExists(context.WithoutCancel(ctx), sessionID)
	switch {
	case errors.Is(err, session.ErrNotFound):
		err = errors.Join(err, s.disk.DeleteAll(sessionID))
	case errors.Is(err, session.ErrDeleting): // Which can be canceled, so the others stay.
		err = errors.Join(err, s.disk.DeleteUnsent(sessionID, id))
	}
	if err != nil {
		return Attachment{}, err // The copy stays, for a client that tries again.
	}
	return copied, nil
}

// Remove deletes an attachment that was not sent. One that was stays, because its message
// names it.
func (s *Service) Remove(ctx context.Context, sessionID, id string) error {
	if err := s.sessions.CheckExists(ctx, sessionID); err != nil {
		return err
	}
	id, err := folderID(id)
	if err != nil {
		return err
	}
	return s.disk.DeleteUnsent(sessionID, id)
}

// Read returns an attachment and what it holds.
func (s *Service) Read(ctx context.Context, sessionID, id string) (Attachment, filecontent.Content, error) {
	if err := s.sessions.CheckExists(ctx, sessionID); err != nil {
		return Attachment{}, filecontent.Content{}, err
	}
	id, err := folderID(id)
	if err != nil {
		return Attachment{}, filecontent.Content{}, err
	}
	return s.disk.Read(sessionID, id)
}

// Picture returns the content of an attachment that is an image. For any other, that is
// ErrNotFound: a window would show it as a page.
func (s *Service) Picture(ctx context.Context, sessionID, id string) ([]byte, error) {
	if err := s.sessions.CheckExists(ctx, sessionID); err != nil {
		return nil, err
	}
	id, err := folderID(id)
	if err != nil {
		return nil, err
	}
	return s.disk.ReadPicture(sessionID, id)
}

// Send lets the agent see attachments, and returns each once, in the same order. When one is
// missing, it changes nothing. It can be repeated.
func (s *Service) Send(sessionID string, ids []string) ([]Attachment, error) {
	sent := make([]Attachment, 0, len(ids))
	for _, id := range ids {
		folder, err := folderID(id)
		var found Attachment
		if err == nil {
			found, err = s.disk.Find(sessionID, folder)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %s", err, id)
		}
		if !slices.Contains(sent, found) {
			sent = append(sent, found)
		}
	}
	for _, a := range sent {
		if err := s.disk.MarkSent(sessionID, a.ID); err != nil {
			return nil, err
		}
	}
	return sent, nil
}

// arriving is a file on its way here. It remembers why it stopped, because the disk
// cannot tell that from errors of its own.
type arriving struct {
	content io.Reader
	left    int64
	err     error
}

func (a *arriving) Read(p []byte) (int, error) {
	if a.err != nil {
		return 0, a.err
	}
	n, err := a.content.Read(p)
	a.left -= int64(n)
	switch {
	case a.left < 0:
		a.err = ErrTooLarge
		return 0, a.err
	case err != nil && !errors.Is(err, io.EOF):
		a.err = fmt.Errorf("%w: %w", ErrCutOff, err)
		return n, a.err
	}
	return n, err
}
