# Tandemn control plane

Install resource-map and PostgreSQL together with the
[control-plane Helm chart](charts/tandemn-control-plane/README.md). The chart
provisions the service database and runs Goose on install and upgrade.

- [Resource map service: development, configuration, and tests](resource-map/README.md)
- [Resource map bindings for the Go operator and Python Koi clients](resource-map/bindings/README.md)
