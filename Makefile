.PHONY: chart

DIST ?= $(CURDIR)/dist
export RESOURCE_MAP_IMAGE

# Package everything into a Helm chart, produce a .tar.gz Helm chart compressed tarball
chart:
	@set -eu; \
	printf '%s\n' "$$RESOURCE_MAP_IMAGE" | grep -Eq '^[^@[:space:]]+@sha256:[0-9a-f]{64}$$' || \
		{ echo "Set RESOURCE_MAP_IMAGE to the full image reference with its sha256 digest" >&2; exit 1; }; \
	stage=$$(mktemp -d); \
	trap 'rm -r "$$stage"' EXIT; \
	cp -R charts/tandemn-control-plane "$$stage/"; \
	chart="$$stage/tandemn-control-plane"; \
	yq -i '.resourceMap.image = strenv(RESOURCE_MAP_IMAGE)' "$$chart/values.yaml"; \
	helm lint --strict "$$chart" \
	  --set koi.prometheusURL=http://prometheus:9090,koi.existingSecret=koi-provider \
	  --set-string planPublisher.image=tdcp-plan-publisher:chart-smoke,planPublisher.repository=ssh://git@127.0.0.1:1/plans.git,planPublisher.existingSecret=gitops-credentials; \
	helm package "$$chart" --destination "$(abspath $(DIST))"
