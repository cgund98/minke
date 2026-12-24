// Package terminals serves the interactive shells of the sessions.
package terminals

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	apiv1 "github.com/cgund98/minke/backend/api/v1/terminals"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	"github.com/cgund98/minke/backend/internal/domain/terminal"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/problems"
)

// keepAliveInterval is how often a quiet stream sends a comment, as the event stream does.
const keepAliveInterval = 15 * time.Second

// Controller answers requests about terminals. It never logs what is typed or written:
// people type passwords.
type Controller struct{ terminals *terminal.Service }

// NewController returns a Controller.
func NewController(terminals *terminal.Service) *Controller {
	return &Controller{terminals: terminals}
}

// RegisterRoutes registers the routes.
func (c *Controller) RegisterRoutes(api huma.API) {
	operation := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{
			OperationID: id, Method: method, Path: "/api/v1/sessions/{sessionId}/terminals/{terminalId}" + path,
			Summary: summary, Tags: []string{"Terminals"},
		}
	}
	huma.Register(api, operation("open-terminal", http.MethodPut, "", "Open a terminal with a shell, or find the one that runs"), c.Open)
	huma.Register(api, operation("close-terminal", http.MethodDelete, "", "End a terminal's shell with all that it started"), c.Close)
	huma.Register(api, operation("type-into-terminal", http.MethodPost, "/input", "Type into a shell"), c.Write)
	huma.Register(api, operation("resize-terminal", http.MethodPost, "/size", "Change the size of a shell's terminal"), c.Resize)
	huma.Register(api, operation("report-terminal-drawn", http.MethodPost, "/drawn",
		"Say how much of the output is on the screen. The shell waits for a window that is far behind"), c.Drawn)

	stream := operation("stream-terminal", http.MethodGet, "/stream", "Follow what a shell writes, as server-sent events")
	stream.Middlewares = huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
		ctx.SetHeader("Cache-Control", "no-cache")
		next(ctx)
	}}
	sse.Register(api, stream, map[string]any{
		"output": apiv1.TerminalOutput{}, "replayed": apiv1.TerminalReplayed{}, "ended": apiv1.TerminalEnded{},
	}, c.Stream)
}

// Open handles PUT /api/v1/sessions/{sessionId}/terminals/{terminalId}.
func (c *Controller) Open(ctx context.Context, in *apiv1.OpenInput) (*apiv1.OpenOutput, error) {
	opened, err := c.terminals.Open(ctx, in.SessionID, in.TerminalID, sandbox.TerminalSize(in.Body))
	if err != nil {
		return nil, problems.From(ctx, err)
	}
	return &apiv1.OpenOutput{Body: apiv1.OpenedTerminal{ID: opened.ID, Number: opened.Number, ShellID: opened.ShellID}}, nil
}

// Close handles DELETE /api/v1/sessions/{sessionId}/terminals/{terminalId}.
func (c *Controller) Close(ctx context.Context, in *apiv1.Input) (*struct{}, error) {
	return nil, problems.From(ctx, c.terminals.Close(ctx, in.SessionID, in.TerminalID))
}

// Write handles POST …/input.
func (c *Controller) Write(ctx context.Context, in *apiv1.WriteInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.terminals.Write(in.SessionID, in.TerminalID, in.Body.ShellID, in.Body.Data))
}

// Resize handles POST …/size.
func (c *Controller) Resize(ctx context.Context, in *apiv1.SizeInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.terminals.Resize(ctx, in.SessionID, in.TerminalID, in.Body.ShellID, sandbox.TerminalSize(in.Body.TerminalSize)))
}

// Drawn handles POST …/drawn.
func (c *Controller) Drawn(ctx context.Context, in *apiv1.DrawnInput) (*struct{}, error) {
	return nil, problems.From(ctx, c.terminals.Drawn(in.SessionID, in.TerminalID, in.Body.ShellID, in.Body.Position))
}

// Stream handles GET …/stream. A shell that is gone is an answer too, since the headers
// are out by then. It ends when the client leaves or the API stops.
func (c *Controller) Stream(ctx context.Context, in *apiv1.StreamInput, send sse.Sender) {
	if send.Comment("open") != nil {
		return
	}
	window, err := c.terminals.Attach(ctx, in.SessionID, in.TerminalID, in.ShellID)
	if err != nil {
		_ = send.Data(apiv1.TerminalEnded{Reason: string(terminal.EndGone)})
		return
	}
	defer window.Close()
	for {
		waitCtx, cancel := context.WithTimeout(ctx, keepAliveInterval)
		piece, err := window.Next(waitCtx)
		cancel()
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, context.DeadlineExceeded):
			err = send.Comment("keep-alive")
		case err != nil:
			return
		case piece.End != nil:
			_ = send.Data(apiv1.TerminalEnded{Reason: string(piece.End.Reason), ExitCode: piece.End.ExitCode})
			return
		case piece.Replayed:
			err = send.Data(apiv1.TerminalReplayed{})
		default:
			err = send.Data(apiv1.TerminalOutput{Data: piece.Output, Position: piece.Position})
		}
		if err != nil {
			return // The client is gone.
		}
	}
}
