# File structure guide

Most files at the root of the repository are shared / tdcp-wide. This includes the Helm charts and some Makefile commands.

### Resource-map

- Makefile - `make` commands for generating the python and Go bindings. The commands in here can be manually run, but are usually invoked from the release workflow
- Dockerfile - Builds only the image for the resource-map service
- bindings/ - Directory to hold most things related to the bindings
    - bindings/go/ - Directly contains the gRPC client stubs. External users (e.g. the cluster-operator) imports the whole resource-map module rather than a client/stubs only module. The downside is that the module dependencies of the service itself (e.g. database connection packages) will be included when the external Go program resolves its dependencies. Also requires an additional Git tag of e.g. `resource-map/v0.0.1`
    - bindings/python/ - Files to aid in generating the python wheel

- cmd/resource-map/migrate.go - Additional file with the `runSchemaCommand` function, called from `main`, handles the separate entrypoints of `migrate|check-schema`. (1 Docker image)

### Overall Helm chart

Most files are in charts/tandemn-control-plane, version is set in Chart.yaml
Makefile at root has a `chart` target for actually making the Helm chart
- Shouldn't do `make chart` for local test/installs, is mostly used for release workflow/packaging
- Will create problems if used locally because service image tags are using their actual `ghcr.io/...` tags, so you also need the images to be already uploaded
- Follow `charts/tandemn-control-plane/README.md` instructions towards bottom for local dev/testing

The files:

- Chart.yaml - Metadata
- values.yaml - Defaults
- templates/_helpers.tpl - 2 reusable templates `tdcp.credentials` and `tdcp.resourceMapDatabaseEnv` (DATABASE_URL & PGPASSWORD)
- templates/credentials.yaml - Generates a new Secret for postgreSQL. Only runs if `Values.postgresql.existingSecret` is not set.
    - Creates a new Secret on first install (no claim) 
    - Will fail if claim is found but no Secret
- templates/postgresql.yaml - Brings up the postgreSQL instance using 1 StatefulSet + 1 Service. 
    - Some if/else related to if `Values.postgresql.existingClaim` is set, if already set, mount the named PVC directly, else use a volumeClaimTemplate
- templates/migration.yaml - Defines the Job that sets up the individual database for each service.
    - The initContainer mounts the PVC, gets an advisory lock and create both the roles and database if absent.
    - The other containers call the actual migration for each service. Convention is to reuse the service image with the `migrate` command.
- templates/resource-map.yaml - Very straightforward deployment of the resource-map service: 1 Service + 1 Deployment
