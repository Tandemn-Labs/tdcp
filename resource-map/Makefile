.PHONY: generate bindings-wheel

PYTHON ?= python3
DIST ?= $(CURDIR)/dist
GO_MODULE := github.com/Tandemn-Labs/tdcp/resource-map
PROTOC_VERSION := 36.2
RESOURCE_MAP_PROTOS := $(wildcard proto/tandemn/resourcemap/v1alpha1/*.proto)

# Generate the go bindings
generate:
	@set -eu; \
	tools=$$(mktemp -d); \
	trap 'rm -rf "$$tools"' EXIT; \
	protoc=protoc; \
	if [ "$$(protoc --version 2>/dev/null)" != "libprotoc $(PROTOC_VERSION)" ]; then \
		case "$$(uname -s)/$$(uname -m)" in \
			Linux/x86_64) platform=linux-x86_64 ;; \
			Linux/aarch64) platform=linux-aarch_64 ;; \
			Darwin/*) platform=osx-universal_binary ;; \
			*) \
				echo "Install protoc $(PROTOC_VERSION) for this platform and add it to PATH." >&2; \
				exit 1 ;; \
		esac; \
		curl -fsSLo "$$tools/protoc.zip" \
			"https://github.com/protocolbuffers/protobuf/releases/download/v$(PROTOC_VERSION)/protoc-$(PROTOC_VERSION)-$$platform.zip"; \
		unzip -q "$$tools/protoc.zip" -d "$$tools/protoc"; \
		protoc="$$tools/protoc/bin/protoc"; \
	fi; \
	GOBIN="$$tools" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12; \
	GOBIN="$$tools" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2; \
	"$$protoc" --proto_path=proto \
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
