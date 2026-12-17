# Resource map client releases

The `.proto` files under `resource-map/proto/tandemn/resourcemap/` are the shared contract.
The resource-map Go module and the Python wheel ship with every tdcp release, including
chart-only changes. `v1alpha1` identifies the API; `vX.Y.Z` identifies the tdcp release.

1. From `resource-map/`, regenerate the checked-in Go package with `make generate` (protoc 36.2).
2. To build the wheel locally, install the build requirements in a Python 3.10+
   virtual environment (`pip install -r bindings/python/requirements-build.txt`)
   and run `make bindings-wheel`. The wheel is written to `dist/`.
3. Follow the [tdcp release instructions](https://github.com/Tandemn-Labs/tdcp/blob/master/charts/tandemn-control-plane/README.md#build-and-release)
   to version the wheel and tag the bundle. CI creates the Go module tag
   `resource-map/vX.Y.Z` at that same commit. Before tagging, configure the
   `tandemn-resource-map` PyPI trusted publisher for repository `Tandemn-Labs/tdcp`,
   workflow `control-plane.yml`, environment `pypi`.

**Go operator** (Go 1.26+):

```sh
go get github.com/Tandemn-Labs/tdcp/resource-map/bindings/go/v1alpha1@v0.1.0
```

```go
import rm "github.com/Tandemn-Labs/tdcp/resource-map/bindings/go/v1alpha1"
```

Construct the client with `rm.NewResourceMapServiceClient(conn)`. If the repository
is private, the consumer needs Git read access and `GOPRIVATE` covering `github.com/Tandemn-Labs/tdcp`.

**Python Koi**:

```sh
pip install tandemn-resource-map==0.1.0
```

```python
from tandemn.resourcemap.v1alpha1 import resource_map_service_pb2 as messages
from tandemn.resourcemap.v1alpha1.resource_map_service_pb2_grpc import ResourceMapServiceStub

def current_resource_map(channel):
    return ResourceMapServiceStub(channel).GetCurrGlobalRM(messages.GetCurrGlobalRMRequest())
```

Neither client needs a protobuf compiler.
