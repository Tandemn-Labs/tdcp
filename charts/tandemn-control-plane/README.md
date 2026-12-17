# Tandemn control plane

This chart installs the resource-map Deployment and a single PostgreSQL 18
StatefulSet. It needs a Kubernetes StorageClass that can provision a
`ReadWriteOnce` volume (the cluster default unless `postgresql.storageClassName`
is set). For a published release:

```sh
helm upgrade --install tandemn oci://ghcr.io/tandemn-labs/charts/tandemn-control-plane \
  --version 0.1.0 --namespace tandemn --create-namespace --wait --wait-for-jobs
```

`rm-tandemn:50051` is the gRPC endpoint in that namespace. The Service is
cluster-internal; cross-cluster operators need authenticated, encrypted transport
with authorized callers. The resource-map listener itself provides neither TLS
nor caller authorization. For private GHCR packages, the installer needs chart
pull access and the namespace's default ServiceAccount needs image pull access.

### Database lifecycle

On a fresh install, Helm creates the `pg-auth-tandemn` Secret and the
StatefulSet requests a 10 GiB claim (`data-pg-tandemn-0`). To provide credentials
yourself, set `postgresql.existingSecret` to a Secret in the same namespace with
keys `postgres-password` and `resource-map-password`. Use this option with
offline templating tools: reusing generated credentials uses Helm's live `lookup`.

A Job runs on each install or upgrade. Its init container waits for PostgreSQL
and creates the login `resource_map_owner` and the `resource_map` database if
absent. The new role receives no instance administration privileges. The Job
then runs the service image's `migrate` command as that owner. Existing roles,
passwords, and data are preserved. New service pods wait for their image's
migrations before starting. To inspect a failed migration:

```sh
kubectl -n tandemn logs job/tandemn-m1 -c provision-database  # replace 1 with the Helm revision
kubectl -n tandemn logs job/tandemn-m1 -c migrate
```

PostgreSQL reattaches its claim on restart. `helm uninstall` retains both the
StatefulSet-created claim (the StatefulSet default) and the generated Secret.
Reinstall with the same release name and namespace to reuse them. To adopt a
restored claim or change release names, stop the old instance first, then
install with `--set postgresql.existingClaim=<claim>,postgresql.existingSecret=<secret>`.
The named claim must contain the image's initialized PostgreSQL 18 data directory
(`18/docker` at the root of the claim). An absent data directory or an unexpected
database owner fails the install. Set `storageSize` and `storageClassName` under
`postgresql` at first install; changing claim templates in place is not supported.

Keep backups separately: deleting the namespace also deletes its claims and
Secrets. Helm rollback does not undo Goose migrations, and a PostgreSQL major
upgrade requires `pg_upgrade` or dump/restore.

### Build and release

One root Git tag `vX.Y.Z` releases the Go module, Python wheel, resource-map
image, and Helm chart together. In the release PR, set `version` and `appVersion`
in `Chart.yaml`, the `resourceMap.image` tag in `values.yaml`, and `project.version`
in `resource-map/bindings/python/pyproject.toml` to the same `X.Y.Z`. After merging, push the
matching tag (for example, `v0.1.0`). Use this procedure for chart-only changes too.

`.github/workflows/control-plane.yml` checks the versions, generated Go bindings,
and protobuf compatibility. It builds the Linux amd64/arm64 image, pins its
**digest** in the chart, and uses the release wheel to test install, upgrade,
and retained-volume reinstall in kind. If a prior release exists, CI submits a
snapshot on that release and replays it on the candidate. On a matching tag it
publishes the tested [wheel to PyPI](../../resource-map/bindings/README.md), creates
the Go module tag `resource-map/vX.Y.Z` at the same commit, pushes the image to
`ghcr.io/tandemn-labs/resource-map`, and finally pushes the chart to GHCR.

To try the checkout in a local kind cluster before publishing:

```sh
docker buildx build --load -t tdcp-resource-map:dev ./resource-map
kind load docker-image tdcp-resource-map:dev
helm upgrade --install tandemn charts/tandemn-control-plane --namespace tandemn --create-namespace \
  --set resourceMap.image=tdcp-resource-map:dev --wait --wait-for-jobs
```

To package locally, supply the digest of the image you built (`helm` and
Mike Farah's `yq` v4 are required):

```sh
make chart RESOURCE_MAP_IMAGE="ghcr.io/tandemn-labs/resource-map@sha256:${IMAGE_DIGEST_HEX}"
```

The resulting `dist/tandemn-control-plane-*.tgz` is installable with Helm;
the referenced images must be available to the cluster.
