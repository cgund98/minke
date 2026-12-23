CREATE TABLE installation (
  id    INTEGER PRIMARY KEY CHECK (id = 1),
  owner TEXT NOT NULL
) STRICT;

-- All times are Unix milliseconds.
CREATE TABLE projects (
  id         TEXT PRIMARY KEY,
  folder     TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  opened_at  INTEGER NOT NULL
) STRICT;

CREATE TABLE sessions (
  id         TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects (id),
  name       TEXT NOT NULL COLLATE NOCASE,
  archived   INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
  created_at INTEGER NOT NULL,
  UNIQUE (project_id, name)
) STRICT;

-- Without a foreign key: a sandbox may outlive its session until it is removed.
CREATE TABLE sandboxes (
  id     TEXT PRIMARY KEY,
  record TEXT NOT NULL -- JSON.
) STRICT;

-- The conversation itself is in the CLI's own files.
CREATE TABLE agent_sessions (
  session_id      TEXT PRIMARY KEY REFERENCES sessions (id) ON DELETE CASCADE,
  runtime         TEXT NOT NULL DEFAULT 'claude',
  conversation_id TEXT NOT NULL DEFAULT '',
  model           TEXT NOT NULL DEFAULT '',
  effort          TEXT NOT NULL DEFAULT '',
  hold_reason     TEXT NOT NULL DEFAULT '',
  run_id          TEXT NOT NULL DEFAULT '',
  last_active_at  INTEGER -- When a person last wrote. Null: never.
) STRICT;

CREATE TABLE session_allowed_calls (
  session_id TEXT NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  call_hash  TEXT NOT NULL,
  PRIMARY KEY (session_id, call_hash)
) STRICT;

-- Messages that the CLI does not have yet.
CREATE TABLE outbox (
  id             TEXT PRIMARY KEY,
  session_id     TEXT NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  position       INTEGER NOT NULL,
  body           TEXT NOT NULL, -- JSON.
  failure_reason TEXT NOT NULL DEFAULT '',
  UNIQUE (session_id, position)
) STRICT;
