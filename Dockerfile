# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

# The runtime base, in one place so the base.name label matches FROM.
# Distroless static has CA certificates, tzdata and /tmp, but no shell or package manager.
# It publishes no version tags; nonroot is its recommended variant (USER below still applies).
ARG BASE_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG BUILDPLATFORM

# Build on the native platform and cross-compile, so multi-arch builds skip emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download && go mod verify

COPY ["cmd/", "cmd/"]
COPY internal/ internal/

ARG TARGETOS
ARG TARGETARCH
ARG HUB_VERSION=dev
ARG HUB_REVISION=unknown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -buildvcs=false -mod=readonly -trimpath \
      -ldflags="-s -w -X main.version=$HUB_VERSION -X main.revision=$HUB_REVISION" \
      -o /out/allure-portal-hub ./cmd/allure-portal-hub \
 && install -d -m 0700 /out/data

FROM ${BASE_IMAGE}
ARG BASE_IMAGE
# Static OCI labels for every build; the release workflow adds version, revision and created.
LABEL org.opencontainers.image.title="Allure Portal Hub" \
      org.opencontainers.image.description="Self-hosted portal for Allure 3 reports from multiple projects, published to Allure Report Storage." \
      org.opencontainers.image.url="https://github.com/jah118/allure-portal-hub" \
      org.opencontainers.image.source="https://github.com/jah118/allure-portal-hub" \
      org.opencontainers.image.documentation="https://github.com/jah118/allure-portal-hub/blob/main/docs/deployment.md" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.base.name="${BASE_IMAGE}"

# No shell in the runtime image, so /data is made in the build stage. Keep UID 10001: existing volumes are owned by it.
COPY --from=build /out/allure-portal-hub /usr/local/bin/allure-portal-hub
COPY --from=build --chown=10001:10001 /out/data /data

ENV DATA_DIR=/data
EXPOSE 8080 8081

USER 10001:10001

HEALTHCHECK --interval=30s --timeout=6s --start-period=20s \
    CMD ["allure-portal-hub", "-healthcheck"]

ENTRYPOINT ["allure-portal-hub"]
