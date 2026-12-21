.PHONY: generate bindings-wheel

PYTHON ?= python3
DIST ?= $(CURDIR)/dist
GO_MODULE := github.com/Tandemn-Labs/tdcp/resource-map
RESOURCE_MAP_PROTOS := $(wildcard proto/tandemn/resourcemap/v1alpha1/*.proto)

# Generate the go bindings
# The protoc version is pinned in the GitHub workflow
generate:
	@set -eu; \
	tools=$$(mktemp -d); \
	trap 'rm -f "$$tools/protoc-gen-go" "$$tools/protoc-gen-go-grpc"; rmdir "$$tools"' EXIT; \
	GOBIN="$$tools" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12; \
	GOBIN="$$tools" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2; \
	protoc --proto_path=proto \
		--plugin=protoc-gen-go="$$tools/protoc-gen-go" \
		--plugin=protoc-gen-go-grpc="$$tools/protoc-gen-go-grpc" \
		--go_out=. --go_opt=module=$(GO_MODULE) \
		--go-grpc_out=. --go-grpc_opt=module=$(GO_MODULE) \
		$(RESOURCE_MAP_PROTOS)

# Generate python wheel
bindings-wheel:
	@set -eu; \
	stage=$$(mktemp -d); \
	trap 'rm -r "$$stage"' EXIT; \
	cp bindings/python/pyproject.toml bindings/README.md "$$stage"; \
	$(PYTHON) -m grpc_tools.protoc -I proto --python_out="$$stage" --pyi_out="$$stage" $(RESOURCE_MAP_PROTOS); \
	$(PYTHON) -m grpc_tools.protoc -I proto --grpc_python_out="$$stage" \
		proto/tandemn/resourcemap/v1alpha1/resource_map_service.proto; \
	$(PYTHON) -m build --wheel --outdir "$(abspath $(DIST))" "$$stage"
