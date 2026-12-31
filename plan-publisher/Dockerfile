# syntax=docker/dockerfile:1
FROM docker.io/mikefarah/yq:4.55.1@sha256:fa87b3ad7c976c0bed64906caf15d7038da29b47d70259a613aa7694de6dc71b AS yq

FROM docker.io/library/alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN apk add --no-cache git openssh-client \
    && addgroup -g 10001 publisher \
    && adduser -D -H -u 10001 -G publisher -h /workspace publisher \
    && install -d -o 10001 -g 10001 /workspace

COPY --from=yq /usr/bin/yq /usr/local/bin/yq
COPY --chmod=0555 publish.sh /usr/local/bin/publish.sh
ENV HOME=/workspace
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/publish.sh"]
