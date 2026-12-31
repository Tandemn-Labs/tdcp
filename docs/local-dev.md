# Instructions for local dev/testing

### Resource map service

For this service, bindings are published for both Go and python
- The Go bindings are simply the checked-in files at the specific Git tags. The release workflow regenerates the bindings just to compare, but isn't the authoritative version.
- The python bindings are built into a wheel by the release workflow and published.


Go bindings:
- Run `make generate` (from resource-map/) to generate the bindings, the output goes to `tdcp/resource-map/bindings/go/`, as-per what is declared in the proto files.

Python bindings:
- Use any venv (Instructions below is run from resource-map/)
- Python bindings file are built in a temp directory and discarded, but the built wheel is placed at dist/ by default
```bash
cd resource-map
uv venv .venv
source .venv/bin/activate

uv pip install -r bindings/python/requirements-build.txt
make bindings-wheel

# Install the built wheel into your venv if you want to test
uv pip install dist/tandemn_resource_map=*.whl

# Make sure service is running first
python samples/rm-test.py
```

Run the service:
- Have a local postgreSQL instance, and make sure you run `resource-map/db/migrations/create_database.sql` already
- Following steps apply the migration and start the resource map service running
```bash
cd resource-map

export DATABASE_URL='postgres://localhost/resource_map' # Change to whatever your instance is
go run ./cmd/resource-map migrate

export CLUSTER_TIMEOUT=5m
go run ./cmd/resource-map
```

### Test Helm chart

```bash
# Create the kind cluster
kind create cluster --name tdcp

# Build the resource map image
docker buildx build --load -t tdcp-resource-map:dev ./resource-map
kind load docker-image --name tdcp tdcp-resource-map:dev

# Apply the Helm charts
helm upgrade --install tandemn charts/tandemn-control-plane \
  --namespace tandemn --create-namespace \
  --set resourceMap.image=tdcp-resource-map:dev \
  --set postgresql.storageSize=10Gi \
  --wait --wait-for-jobs --timeout 5m

# After the previous command returns, the Helm chart should be fully deployed

# Try the resource map endpoint!
kubectl -n tandemn port-forward svc/rm-tandemn 50051:50051
```