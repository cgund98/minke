package claude

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// CopyConversation copies the transcript of the session's conversation, with what the CLI
// keeps beside it, from the user's own ~/.claude to where the session's sandboxes have
// theirs, or back. The CLI must not run. The original stays, so a move that is cut off
// loses nothing, and what an earlier move left is overwritten.
//
// A sandbox can write to its folder. So only regular files are copied, and none outside the
// two folders is read or written.
func (f *SandboxFiles) CopyConversation(ctx context.Context, sessionID string, intoSandbox bool) (err error) {
	stored, err := f.sessions.GetBySessionID(ctx, sessionID)
	if err != nil {
		return err
	}
	source, target := f.Transcripts(sessionID), filepath.Join(f.userSettings, transcriptsFolder)
	if intoSandbox {
		source, target = target, source
	}
	conversation := newHistory(in(source), stored.ConversationID)
	transcript, err := conversation.open()
	if errors.Is(err, errNoTranscript) {
		return nil // Nobody has written yet.
	}
	if err != nil {
		return err
	}
	_ = transcript.Close()
	if err := os.MkdirAll(target, 0o700); err != nil {
		return err
	}
	from, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer from.Close() //nolint:errcheck // Nothing was written.
	to, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, to.Close()) }()

	beside := strings.TrimSuffix(conversation.path, transcriptEnd)
	err = fs.WalkDir(from.FS(), beside, func(name string, entry fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, fs.ErrNotExist):
			return nil // The CLI makes the folder when it needs it.
		case err != nil:
			return err
		case !entry.Type().IsRegular():
			return nil
		}
		return copyFile(from, to, name)
	})
	if err != nil {
		return err
	}
	// Last: once it is there, the conversation is.
	return copyFile(from, to, conversation.path)
}

// copyFile replaces the file at once, so that nobody reads half of it.
func copyFile(from, to *os.Root, name string) (err error) {
	source, err := openRegular(from, name)
	if err != nil {
		return err
	}
	defer source.Close() //nolint:errcheck // Nothing was written.
	if err := to.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err
	}
	temporary := name + "." + rand.Text() + ".new"
	target, err := to.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(target, source)
	if err = errors.Join(err, target.Close()); err == nil {
		err = to.Rename(temporary, name)
	}
	if err != nil {
		_ = to.Remove(temporary)
	}
	return err
}
