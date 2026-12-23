# Repository

Where code goes, and what may depend on what. [Architecture](../concepts/architecture.md) explains why.

## Top level

| Path | Holds |
| --- | --- |
| `backend/` | The Go API |
| `frontend/src/` | The UI |
| `frontend/src-tauri/` | The Tauri shell |
| `openapi/` | The generated API description |
| `scripts/` | What the Make targets run |
| `docs/` | This book |

## Backend

| Layer | Path | Role |
| --- | --- | --- |
| Presentation | `backend/internal/presentation/httpapi/` | Routes. Validate, call a service, map the result |
| Domain | `internal/domain/` | Rules, and the interfaces they need. No I/O |
| Adapters | `internal/adapters/` | Databases, programs, and services behind those interfaces |

The domain and adapter folders have no code yet; create each with its first file. Dependencies point at the domain. `backend/internal/bootstrap/` builds everything. `backend/api/v1/` holds the public types, one folder per area.

## Frontend

| Path | Holds |
| --- | --- |
| `frontend/src/app/` | The window itself |
| `frontend/src/api/` | Typed HTTP |
| `frontend/src/state/` | Stores that several features read |
| `frontend/src/infra/` | The only code that imports `@tauri-apps/*` |
| `frontend/src/styles/` | Colours and global styles |

New product screens go in `features/<name>/`, and generic parts in `components/ui/`. Neither exists yet.

## Verification

`frontend/eslint.config.js` refuses Tauri imports outside `infra/`. In Go, the `depguard` rules in `backend/.golangci.yml` check imports:

- The domain may import only itself and the standard library, without the packages that do I/O. Its tests may also use testify.
- Adapters may not import presentation or bootstrap.

They see imports, not behavior: a domain package could still read the clock, for example.
