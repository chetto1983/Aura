# syntax=docker/dockerfile:1.7
# The team CRM in Go (cmd/aura-crm), built from the repository root. It takes the place of
# docker/aura-crm, and its name, when the module moves to it
# (docs/superpowers/specs/2026-12-27-crm-go-design.md, section 10). Until then scripts/crm_oracle.sh
# and `scripts/lab_vm_deploy.sh crm` build it, and nothing publishes it. The lab takes only the last
# stage, from its FROM on, and copies in a binary built outside.
FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
# Three tries, for the reason docker/arcadedb-mcp/Dockerfile gives.
RUN --mount=type=cache,target=/go/pkg/mod set -e; \
    for attempt in 1 2 3; do \
      if go mod download; then break; fi; \
      if [ "$attempt" = 3 ]; then echo "go mod download failed after 3 attempts" >&2; exit 1; fi; \
      echo "go mod download failed (attempt $attempt); retrying" >&2; \
      sleep $((attempt * 5)); \
    done

COPY cmd/aura-crm ./cmd/aura-crm
COPY internal ./internal

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/aura-crm ./cmd/aura-crm

FROM alpine:3.25

# The builders pass scripts/apt_week.sh, so Alpine's fixes come in once a week.
ARG APT_WEEK=""

RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates \
    && addgroup -S -g 65532 nonroot \
    && adduser -S -D -H -u 65532 -G nonroot nonroot

COPY --from=build --chmod=0755 /out/aura-crm /usr/local/bin/aura-crm

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/aura-crm"]
