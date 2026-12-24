// Package terminals defines the public contract of the interactive shells.
package terminals

import "github.com/cgund98/minke/backend/api/v1/sessions"

// Input names a terminal of a session.
type Input struct {
	sessions.SessionInput
	TerminalID string `path:"terminalId" pattern:"^[A-Za-z0-9_-]{1,64}$" doc:"Chosen by whoever opens the terminal"`
}

// TerminalSize is in characters.
type TerminalSize struct {
	Columns uint16 `json:"columns" minimum:"1" maximum:"2000"`
	Rows    uint16 `json:"rows" minimum:"1" maximum:"2000"`
}

// OpenedTerminal is a terminal with the shell that runs in it.
type OpenedTerminal struct {
	ID      string `json:"id"`
	Number  int    `json:"number" doc:"For people. The lowest that was free in the session"`
	ShellID string `json:"shellId" doc:"Each shell has its own, so that late input never reaches the next one"`
}

// ShellInput is what somebody has typed.
type ShellInput struct {
	ShellID string `json:"shellId" minLength:"1" maxLength:"64"`
	Data    []byte `json:"data" doc:"The bytes, in Base64"`
}

// ShellSize is a new size for a shell's terminal.
type ShellSize struct {
	ShellID string `json:"shellId" minLength:"1" maxLength:"64"`
	TerminalSize
}

// ShellDrawn is how far a window has come.
type ShellDrawn struct {
	ShellID  string `json:"shellId" minLength:"1" maxLength:"64"`
	Position int64  `json:"position" minimum:"0" doc:"The position of the last output that is on the screen"`
}

// OpenInput is the request of PUT /api/v1/sessions/{sessionId}/terminals/{terminalId}.
type OpenInput struct {
	Input
	Body TerminalSize
}

// OpenOutput is its response.
type OpenOutput struct{ Body OpenedTerminal }

// StreamInput is the request of GET …/stream.
type StreamInput struct {
	Input
	ShellID string `query:"shellId" minLength:"1" maxLength:"64" required:"true"`
}

// WriteInput is the request of POST …/input.
type WriteInput struct {
	Input
	Body ShellInput
}

// SizeInput is the request of POST …/size.
type SizeInput struct {
	Input
	Body ShellSize
}

// DrawnInput is the request of POST …/drawn.
type DrawnInput struct {
	Input
	Body ShellDrawn
}

// TerminalOutput is a piece of what a shell writes.
type TerminalOutput struct {
	Data     []byte `json:"data" doc:"The bytes, in Base64. Not always text, and a letter may be cut in two"`
	Position int64  `json:"position" doc:"The shell's bytes up to the end of this piece"`
}

// TerminalReplayed marks the end of the output that was there before. What follows is new.
type TerminalReplayed struct{}

// TerminalEnded is the last event.
type TerminalEnded struct {
	Reason   string `json:"reason" enum:"exited,sandbox_stopped,taken_over,not_drawn,gone" doc:"taken_over: another window shows it now. not_drawn: this window has not said for too long how far it is. After both, the shell goes on"`
	ExitCode *int   `json:"exitCode,omitempty"`
}
