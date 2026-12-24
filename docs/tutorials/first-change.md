# Your first change

In this tutorial you add a small feature through every layer: a route that greets someone, and a line in the window that shows it. You write the tests first, see it running, and then throw it away. On the way you meet every tool you need for real work.

You need the programs listed in [Run Minke](../guides/development.md), and a checkout where `git status` shows no changes.

## 1. Start Minke

```bash
make setup
make up
```

`make up` ends with the addresses of your own copy, and `"status":"ok"` on the `health` line. Open the `UI` address. The page asks you to choose a project.

## 2. Write a failing API test

API tests start the real program and call it over HTTP. Create this file:

```go title="backend/tests/api/greeting_test.go"
package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cgund98/minke/backend/api/v1/greeting"
)

func TestGreeting(t *testing.T) {
	t.Parallel()
	s := startServer(t)

	got := decode[greeting.Greeting](t, s.do(t, http.MethodGet, "/api/v1/greetings/Ada", nil, nil), http.StatusOK)
	require.Equal(t, greeting.Greeting{Message: "Hello, Ada"}, got)

	tooLong := s.do(t, http.MethodGet, "/api/v1/greetings/"+strings.Repeat("a", 41), nil, nil)
	require.Equal(t, http.StatusUnprocessableEntity, tooLong.status)
}
```

Run it:

```bash
make test-api
```

It fails, because the package `api/v1/greeting` does not exist. That is the point: you now know the test can fail.

## 3. Describe the route's types

The public types of each area have a folder of their own:

```go title="backend/api/v1/greeting/schemas.go"
// Package greeting defines the public contract of the greeting endpoint.
package greeting

// GetInput is the request of GET /api/v1/greetings/{name}.
type GetInput struct {
	Name string `path:"name" maxLength:"40" doc:"Who to greet"`
}

// Greeting is what the API says to someone.
type Greeting struct {
	Message string `json:"message" doc:"The greeting"`
}

// GetOutput is the response of GET /api/v1/greetings/{name}.
type GetOutput struct {
	Body Greeting
}
```

The tags are not only documentation. The API refuses a longer name because of `maxLength`.

The body is called `Greeting` and not `Response`, because its name goes into the API description, where every name must be unique. The API does not start when two areas use the same one.

## 4. Answer the request

A controller connects a route to the code that answers it:

```go title="backend/internal/presentation/httpapi/greeting/controller.go"
// Package greeting serves the greeting endpoint.
package greeting

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	apiv1 "github.com/cgund98/minke/backend/api/v1/greeting"
)

// Controller answers greeting requests.
type Controller struct{}

// NewController returns a Controller.
func NewController() *Controller { return &Controller{} }

// RegisterRoutes registers the greeting route.
func (c *Controller) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-greeting",
		Method:      http.MethodGet,
		Path:        "/api/v1/greetings/{name}",
		Summary:     "Greet someone",
		Tags:        []string{"Greeting"},
	}, c.Get)
}

// Get handles GET /api/v1/greetings/{name}.
func (c *Controller) Get(_ context.Context, in *apiv1.GetInput) (*apiv1.GetOutput, error) {
	return &apiv1.GetOutput{Body: apiv1.Greeting{Message: "Hello, " + in.Name}}, nil
}
```

In `backend/internal/bootstrap/bootstrap.go`, import the package above the health one, and register it below the health controller:

```go title="backend/internal/bootstrap/bootstrap.go"
	"github.com/cgund98/minke/backend/internal/presentation/httpapi/greeting"
```

```go title="backend/internal/bootstrap/bootstrap.go"
	greeting.NewController().RegisterRoutes(router.API())
```

Run `make test-api` again. It passes.

This route has no rules worth the name, so it stops here. Real ones go in the domain layer; see [Architecture](../concepts/architecture.md#inside-the-api).

## 5. Show it in the window

Give the UI the new route's types:

```bash
make generate
```

In `frontend/src/app/App.svelte`, add this below the line with `<Workbench`:

```svelte title="frontend/src/app/App.svelte"
  {#await connection.status.client.GET( '/api/v1/greetings/{name}', { params: { path: { name: 'Ada' } } } ) then { data }}
    <p style="position: fixed; right: 20px; bottom: 12px">{data?.message}</p>
  {/await}
```

Change the path to one that does not exist, and run `make lint-web`: it fails, because the types come from the API. Change it back.

## 6. See it

The API is a compiled program, so start it again. The UI reloads by itself.

```bash
make up
make shot
```

Open `.stack/shot.png`. It says "Hello, Ada" in the bottom right corner. The request is in `.stack/api.log`.

## 7. Keep it working

End-to-end tests check what a person sees. Create one:

```ts title="frontend/e2e/greeting.spec.ts"
import { expect, test } from './test'

test('greets the user', async ({ page }) => {
  await page.goto('/')

  await expect(page.getByText('Hello, Ada')).toBeVisible()
})
```

```bash
make test-e2e ARGS="-g greets"
```

One test passes. Before finishing real work you would also run `make fix`, `make lint`, and `make test`.

## 8. Clean up

Stop your copy and remove the exercise:

```bash
make down
git restore backend frontend openapi
rm -r backend/api/v1/greeting backend/internal/presentation/httpapi/greeting
rm backend/tests/api/greeting_test.go frontend/e2e/greeting.spec.ts
```

`git status` shows no changes again.

## Where to go next

- [Architecture](../concepts/architecture.md) explains the parts you just touched.
- [Test a change](../guides/testing.md) covers which test to write when.
- `docs/roadmap.md` in the repository shows what to build next.
