// Package bootstrap is the composition root: it builds the adapters, services,
// and routes that minke-api serves and export-openapi describes.
package bootstrap

import (
	"github.com/cgund98/minke/backend/internal/domain/agent"
	"github.com/cgund98/minke/backend/internal/domain/attachment"
	"github.com/cgund98/minke/backend/internal/domain/branch"
	"github.com/cgund98/minke/backend/internal/domain/chat"
	"github.com/cgund98/minke/backend/internal/domain/codereview"
	"github.com/cgund98/minke/backend/internal/domain/events"
	"github.com/cgund98/minke/backend/internal/domain/project"
	"github.com/cgund98/minke/backend/internal/domain/sandbox"
	sandboxconfig "github.com/cgund98/minke/backend/internal/domain/sandbox/config"
	"github.com/cgund98/minke/backend/internal/domain/session"
	"github.com/cgund98/minke/backend/internal/domain/terminal"
	"github.com/cgund98/minke/backend/internal/domain/worktreefiles"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/attachments"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/branches"
	chatapi "github.com/cgund98/minke/backend/internal/presentation/httpapi/chat"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/codereviews"
	eventsapi "github.com/cgund98/minke/backend/internal/presentation/httpapi/events"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/files"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/health"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/projects"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/running"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/sessions"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/terminals"
)

// Services are what the routes need. To describe the routes, none is needed.
type Services struct {
	Chats    *chat.Service
	Overview *agent.OverviewService
	Projects *project.Service
	// SandboxConfigs are how the projects want their sandboxes.
	SandboxConfigs *sandboxconfig.Service
	// SandboxRuntimes knows what can run sandboxes here.
	SandboxRuntimes projects.SandboxRuntimes
	Sessions        *session.Service
	Attachments     *attachment.Service
	Branches        *branch.Service
	Reviews         *codereview.Service
	Files           *worktreefiles.Service
	Sandboxes       *sandbox.Service
	Terminals       *terminal.Service
	// Events carries what happens to every open window.
	Events *events.Bus
}

// NewRouter returns the router with every route registered.
func NewRouter(opts httpapi.Options, services Services) *httpapi.Router {
	router := httpapi.NewRouter(opts)
	bus := services.Events
	eventsapi.NewController(bus).RegisterRoutes(router.API())
	health.NewController(opts.Version, bus).RegisterRoutes(router.API())
	projects.NewController(services.Projects, services.Sessions, services.SandboxConfigs, services.SandboxRuntimes).RegisterRoutes(router.API())
	sessions.NewController(services.Sessions, services.Reviews, services.Terminals).RegisterRoutes(router.API())
	branches.NewController(services.Branches).RegisterRoutes(router.API())
	attachments.NewController(services.Attachments).RegisterRoutes(router.API())
	files.NewController(services.Files).RegisterRoutes(router.API())
	terminals.NewController(services.Terminals).RegisterRoutes(router.API())
	running.NewController(services.Overview, services.Sandboxes, services.Terminals).RegisterRoutes(router.API())
	codereviews.NewController(services.Reviews).RegisterRoutes(router.API())
	chatapi.NewController(services.Chats, services.Overview).RegisterRoutes(router.API())
	return router
}
