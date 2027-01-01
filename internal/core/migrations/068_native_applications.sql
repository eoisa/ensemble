-- Bind the application and its approved rights to a one-use PKCE exchange.
-- The two columns cannot be changed by runtime roles after approval.
ALTER TABLE ensemble.terminals
 ADD COLUMN application text NOT NULL DEFAULT '',
 ADD COLUMN access_scope text NOT NULL DEFAULT '',
 ADD CONSTRAINT native_scope CHECK (
    (application='' AND access_scope='') OR
    (application<>'' AND NOT control AND access_scope IN ('workflows','full'))
 );
