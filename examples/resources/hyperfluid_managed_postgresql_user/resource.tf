resource "hyperfluid_managed_postgresql_user" "editor" {
  managed_postgresql = hyperfluid_managed_postgresql.db.id
  username           = "app_editor"
  permission_level   = "editor"
}

# An application's runtime role: it reads and writes the tables its schema
# owner grants it (a migration role, for instance) and may create nothing.
resource "hyperfluid_managed_postgresql_user" "runtime" {
  managed_postgresql = hyperfluid_managed_postgresql.db.id
  username           = "app_runtime"
  permission_level   = "writer"
}
