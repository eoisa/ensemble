-- Offline restoration is a different control from an ordinary workspace freeze.
-- An unpredictable incarnation also fences processes from a newer timeline.
ALTER TABLE ensemble.workspaces
 ADD COLUMN incarnation text NOT NULL DEFAULT '',
 ADD COLUMN recovery_case text NOT NULL DEFAULT '',
 ADD COLUMN recovery_pending boolean NOT NULL DEFAULT false,
 ADD COLUMN recovery_receipt text NOT NULL DEFAULT '';
