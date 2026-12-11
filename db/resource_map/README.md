# Resource map database

The resource map service owns the `resource_map` database in the shared
PostgreSQL instance. Its tables use the default `public` schema.

Create the database once, then apply the initial schema from the repository root:

```sh
psql --dbname=postgres --set=ON_ERROR_STOP=on --file=db/resource_map/create_database.sql
psql --dbname=resource_map --set=ON_ERROR_STOP=on --file=db/resource_map/schema.sql
```

Use the shared instance's connection settings and the service's database-owner
role. Database creation requires `CREATEDB`; the executing role owns the database.
Database creation is separate because PostgreSQL forbids it inside a transaction.

- `cluster_resource_maps` stores immutable protobuf snapshots by cluster ID and
  logical counter. `accepted_at` is database-side acceptance time for timeout checks.
- `latest_cluster_resource_maps` points to each cluster's latest accepted snapshot
  and preserves its high-water mark. The foreign key prevents history cleanup from
  deleting a snapshot still referenced as latest.
- Submission handling must serialize writes for the same cluster, including first
  submissions, and insert the snapshot and advance its pointer in one transaction.
  Counter range constraints enforce protobuf's `uint64` bounds, not monotonicity;
  the service must reject counter regression and conflicting retries.
- The service must validate that indexed cluster IDs and counters match their
  protobuf payloads. Compare retries by protobuf content, not serialized bytes.
- Current reads join the two tables and filter on `accepted_at`. Timeout does not
  delete either table's rows. Historical reads fetch exact cluster/counter pairs,
  without timeout filtering, and fail if any requested snapshot is unavailable.

The service uses the required `CLUSTER_TIMEOUT` setting as a shared timeout for all
clusters. History is retained indefinitely until a replay retention window and
cleanup policy are defined.
