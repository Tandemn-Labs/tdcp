# Resource map service

The Go gRPC service stores complete cluster snapshots in the dedicated
`resource_map` PostgreSQL database and implements the contract in
[`resource_map_service.proto`](proto/tandemn/resourcemap/v1alpha1/resource_map_service.proto).
See [client bindings](bindings/README.md) for the Go operator and Python Koi clients.

Run the commands below from `resource-map/`. The service requires Go 1.26 or newer.
Create and migrate the database by following [`db/README.md`](db/README.md), then run:

```sh
DATABASE_URL='postgres://resource_map_owner@localhost/resource_map' CLUSTER_TIMEOUT=2m go run ./cmd/resource-map
```

Connection credentials should come from your deployment's secret configuration,
not committed files.

| Setting | Behavior |
| --- | --- |
| `DATABASE_URL` | Required; connects to the service-owned PostgreSQL database. Standard pgx connection/pool settings are supported. |
| `CLUSTER_TIMEOUT` | Required Go duration, at least `1us`; one shared timeout for all clusters, measured from database-side acceptance time. |
| `GRPC_LISTEN_ADDR` | Defaults to `127.0.0.1:50051`. |

Startup verifies the database tables. `SIGINT` and `SIGTERM` allow up to ten seconds
for graceful gRPC shutdown before active RPCs are canceled and the pool is closed.

The listener has **no built-in TLS or caller authorization**. Keep it on loopback
or behind authenticated, encrypted internal transport with authorized trusted
callers; do not expose it publicly. Set `GRPC_LISTEN_ADDR` deliberately when making
it reachable outside the process's host. The service uses gRPC's default message
size limits.

- Submissions serialize per cluster across service replicas using PostgreSQL
  transaction-scoped advisory locks. Snapshot insertion and latest-pointer updates
  commit together. Equal counters are rejected with `ALREADY_EXISTS`; lower
  counters are rejected with `FAILED_PRECONDITION`.
- Current reads apply timeout filtering in one query without deleting cluster state.
- Historical reads reconstruct exactly the supplied vector clock, regardless of
  timeout, and fail if any requested snapshot is missing.
- All snapshot history is retained for now; storage grows until a replay retention
  policy and cleanup are implemented.

## Generate and test

Generated Go bindings are included. Regenerate them after protobuf changes with
`make generate` (requires `protoc`; the Go generators are version-pinned).

Build the service image locally with `docker buildx build --load -t tdcp-resource-map:dev .`.
The default entrypoint starts the service; `migrate` applies the bundled Goose
migrations and `check-schema` checks for pending migrations without writing.
Both commands use `DATABASE_URL` and do not require `CLUSTER_TIMEOUT`.

```sh
go vet ./...
go test -race ./...
```

Integration tests use real PostgreSQL and gRPC clients, creating a disposable local
PostgreSQL instance and database without touching an existing instance. They need
`initdb` and `pg_ctl` on `PATH` and a non-root user; otherwise they explicitly skip.
