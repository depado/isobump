FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS builder

# A freshly pushed tag may not be indexed by the module proxy yet; Go then
# falls back to fetching the module over VCS, which shells out to git.
RUN apk add --no-cache git

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .

# Cross-compile for the buildx target platform: no QEMU needed for arm64.
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/isobump .

FROM gcr.io/distroless/static@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a AS distroless
COPY --from=builder /out/isobump /usr/local/bin/isobump
ENTRYPOINT ["/usr/local/bin/isobump"]
