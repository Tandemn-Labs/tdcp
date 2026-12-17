# Resource map database

The resource map service owns the `resource_map` database in the shared
PostgreSQL instance. Its tables use the default `public` schema.

The [control-plane chart](../../charts/tandemn-control-plane/README.md) handles
provisioning and migration. The steps below are for running the service directly.

Install Goose and put it on `PATH`:

```sh
go install github.com/pressly/goose/v3/cmd/goose@v3.27.3
```

From `resource-map/`, create the database if missing using the shared instance's
connection settings and the service's database-owner role. The role needs
`CREATEDB` for this step and becomes the owner of the new database.

```sh
psql --dbname=postgres --set=ON_ERROR_STOP=on --file=db/create_database.sql
```

Before starting or upgrading the service, run Goose once per deployment. Set
`GOOSE_DBSTRING` in the environment to the owner's PostgreSQL connection string
for `resource_map`, without any `pool_*` settings from the service's `DATABASE_URL`.

```sh
export GOOSE_DRIVER=postgres
goose -env none -dir db/migrations -table public.goose_db_version up
goose -env none -dir db/migrations -table public.goose_db_version status
```

Goose records applied migrations in `public.goose_db_version`. The initial
migration refuses rollback because dropping the tables would delete snapshot
history. To add a migration, run
`goose -dir db/migrations -s create descriptive_name sql`.

- `cluster_resource_maps` stores immutable protobuf snapshots by cluster ID and
  logical counter. `accepted_at` is database-side acceptance time for timeout checks.
- `latest_cluster_resource_maps` points to each cluster's latest accepted snapshot. 
  The foreign key prevents history cleanup from deleting a snapshot still referenced as latest.
- Submission handling must serialize writes for the same cluster, including first
  submissions, and insert the snapshot and advance its pointer in one transaction.
  Counter range constraints enforce protobuf's `uint64` bounds, not monotonicity;
  the service rejects counters at or below the cluster's latest counter.
- The service must validate that indexed cluster IDs and counters match their
  protobuf payloads.
- Current reads join the two tables and filter on `accepted_at`. Timeout does not
  delete either table's rows. Historical reads fetch exact cluster/counter pairs,
  without timeout filtering, and fail if any requested snapshot is unavailable.

The service uses the required `CLUSTER_TIMEOUT` setting as a shared timeout for all
clusters. History is retained indefinitely until a replay retention window and
cleanup policy are defined.
