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

-- Which contents of a project's .minke/sandbox.toml the user agreed to run.
CREATE TABLE sandbox_config_approvals (
  project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
  revision   TEXT NOT NULL, -- The content's hash.
  PRIMARY KEY (project_id, revision)
) STRICT;

-- A session has a Git worktree of its own, or works in the project's folder. The worktree's
-- folder and branch keep the name they were created with when the session is renamed.
CREATE TABLE sessions (
  id         TEXT PRIMARY KEY,
  project_id TEXT NOT NULL REFERENCES projects (id),
  name       TEXT NOT NULL COLLATE NOCASE,
  archived   INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
  created_at INTEGER NOT NULL,
  -- Set while the session is being deleted, so that a crash cannot bring half of it back:
  -- the next start goes on. In 'stopping' nothing is gone yet. 'removing' is set before
  -- anything is.
  deletion_phase TEXT NOT NULL DEFAULT '' CHECK (deletion_phase IN ('', 'stopping', 'removing')),

  -- What a worktree is made of. NULL, all five: the session works in the project's folder.
  worktree_state      TEXT CHECK (worktree_state IN ('creating', 'created', 'restoring')),
  worktree_folder     TEXT,
  branch              TEXT COLLATE NOCASE,
  base_branch         TEXT,
  base_commit         TEXT,

  -- Where Git keeps what belongs to this worktree alone: .git/worktrees/<id>.
  registration_folder TEXT NOT NULL DEFAULT '',
  -- Why it could not be created or restored.
  worktree_failure    TEXT NOT NULL DEFAULT '',
  -- The agent has not been told yet that the worktree was restored.
  worktree_restored   INTEGER NOT NULL DEFAULT 0 CHECK (worktree_restored IN (0, 1)),
  -- What to do with the worktree, once deletion_phase is set.
  worktree_removal    TEXT NOT NULL DEFAULT ''
    CHECK (worktree_removal IN ('', 'remove', 'discard', 'keep')),

  -- What this commit reaches counts as our own, although somebody else made it.
  brought_in_commit TEXT NOT NULL DEFAULT '',
  -- The Git step under way, and what can be undone. JSON.
  git_step          TEXT NOT NULL DEFAULT '',
  undo              TEXT NOT NULL DEFAULT '',
  -- A rebase that waits for a person at a conflict. JSON.
  paused_rewrite    TEXT NOT NULL DEFAULT '',

  -- 0: none is known.
  code_review_number INTEGER NOT NULL DEFAULT 0,
  -- Only what is final. Whether one is open, the host is asked.
  code_review_status TEXT NOT NULL DEFAULT ''
    CHECK (code_review_status IN ('', 'merged', 'closed')),
  -- The source branch was changed, and the code review follows with the next push.
  code_review_retarget INTEGER NOT NULL DEFAULT 0 CHECK (code_review_retarget IN (0, 1)),
  UNIQUE (project_id, name),
  CHECK ((worktree_state IS NULL) = (worktree_folder IS NULL)
     AND (worktree_state IS NULL) = (branch IS NULL)
     AND (worktree_state IS NULL) = (base_branch IS NULL)
     AND (worktree_state IS NULL) = (base_commit IS NULL))
) STRICT;

-- A disk may not tell apart names that differ only in case.
CREATE UNIQUE INDEX session_branch ON sessions (project_id, branch);

-- Remarks and failed checks of code reviews that the agent was sent.
CREATE TABLE sent_feedback (
  session_id TEXT NOT NULL REFERENCES sessions (id) ON DELETE CASCADE,
  item_id    TEXT NOT NULL, -- The host's.
  message_id TEXT NOT NULL,
  sent_at    INTEGER NOT NULL,
  PRIMARY KEY (session_id, item_id)
) STRICT;

-- Where a session works. The container or VM is outside the database, so the session cannot
-- be deleted before somebody has removed it, and this row.
CREATE TABLE sandboxes (
  id         TEXT PRIMARY KEY, -- A UUID. The session gets another one with another runtime.
  session_id TEXT NOT NULL UNIQUE REFERENCES sessions (id) ON DELETE RESTRICT,
  runtime    TEXT NOT NULL CHECK (runtime IN ('host', 'docker', 'microvm')),
  record     TEXT NOT NULL -- What the engine knows beside that. JSON.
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
  -- What filled the model's context when the agent last said so. JSON. Empty: not known.
  context_usage   TEXT NOT NULL DEFAULT '',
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
