# syntax=docker/dockerfile:1
# Rivals of Aether's first-party web side: match telemetry (stats.rivalsofaether.com)
# and the in-game news CDN (www.rivalsofaether.com). Plain HTTP on 23570 behind the
# TLS terminator; health on 23571. Netplay (NEX 4.6.4) is served by switch-nex.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOWORK=off go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/rivals-of-aetherd ./cmd/rivals-of-aetherd

FROM gcr.io/distroless/static@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
COPY --from=build /out/rivals-of-aetherd /rivals-of-aetherd
USER nonroot:nonroot
EXPOSE 23570 23571
ENTRYPOINT ["/rivals-of-aetherd"]
