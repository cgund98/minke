-- Set before anything of the session is deleted, so that a crash cannot bring half
-- of it back: the next start finishes the deletion.
ALTER TABLE sessions ADD COLUMN deleting INTEGER NOT NULL DEFAULT 0 CHECK (deleting IN (0, 1));
