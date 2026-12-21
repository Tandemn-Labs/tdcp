# Compile the resource-map service binary
FROM --platform=$BUILDPLATFORM golang:1.26.10-bookworm@sha256:5de7c99eb78ca5e515a4c340235d0955ec5964a5071c492c15503d7c267da473 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY bindings/go/ bindings/go/
COPY internal/ internal/
ARG TARGETARCH
# Builds the resource-map binary
# CGO_ENABLED - No libc deps
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/resource-map ./cmd/resource-map

# Final container image
FROM scratch
COPY --from=build /out/resource-map /resource-map
COPY db/migrations/ /db/migrations/
USER 65532:65532
EXPOSE 50051
ENTRYPOINT ["/resource-map"]
