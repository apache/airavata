-- Grants ADMIN workflow:manage_any, the override that lets a caller read, edit and
-- delete workflow templates and runs they do not own, as process:manage_any does for
-- processes. Without it a template or run is visible to its owner alone.

INSERT INTO "role_permissions" ("role","permission") VALUES
  ('ADMIN','workflow:manage_any');
