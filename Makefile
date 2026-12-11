.PHONY: generate

generate:
	@set -eu; \
	tools=$$(mktemp -d); \
	trap 'rm -f "$$tools/protoc-gen-go" "$$tools/protoc-gen-go-grpc"; rmdir "$$tools"' EXIT; \
	GOBIN="$$tools" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12; \
	GOBIN="$$tools" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2; \
	protoc --proto_path=proto \
		--plugin=protoc-gen-go="$$tools/protoc-gen-go" \
		--plugin=protoc-gen-go-grpc="$$tools/protoc-gen-go-grpc" \
		--go_out=. --go_opt=module=tandemn.com/tdcp \
		--go-grpc_out=. --go-grpc_opt=module=tandemn.com/tdcp \
		$(wildcard proto/tandemn/resourcemap/v1alpha1/*.proto)
