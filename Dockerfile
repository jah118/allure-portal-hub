# syntax=docker/dockerfile:1

ARG BUILDPLATFORM

# Build on the native platform and cross-compile, so multi-arch builds skip emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download && go mod verify

COPY ["cmd/", "cmd/"]
COPY internal/ internal/

ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/allure-portal-hub ./cmd/allure-portal-hub

FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

RUN addgroup -S -g 10001 app \
 && adduser -S -D -H -u 10001 -G app app \
 && install -d -m 0700 -o app -g app /data

COPY --from=build /out/allure-portal-hub /usr/local/bin/allure-portal-hub

ENV DATA_DIR=/data
EXPOSE 8080 8081

USER 10001:10001

HEALTHCHECK --interval=30s --timeout=6s --start-period=20s \
    CMD ["allure-portal-hub", "-healthcheck"]

ENTRYPOINT ["allure-portal-hub"]
