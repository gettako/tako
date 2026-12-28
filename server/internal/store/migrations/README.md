# Migrations

The schema, one file per table: `00042_users.sql` to `00077_service_rate_limits.sql`. Read these to
see a table as it is.

- **A change** is a new file numbered after the newest, such as `00078_<what>.sql`, with `-- +goose
  Up` and `-- +goose Down`. Never edit a file that has been released: clusters have already run it.
- **`../migrations_legacy/`** holds migrations 1 to 41 as they shipped. They only bring a database
  from before the per-table files up to 41; `Migrate` then records 42 to 77 without running them.
  Nothing is added there.
- `TestPerTableSchemaIsTheLegacySchema` proves 42 to 77 create exactly what 1 to 41 left.
