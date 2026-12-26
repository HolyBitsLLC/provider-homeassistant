FROM --platform=$BUILDPLATFORM golang:1.25 AS builder
WORKDIR /workspace

ARG TARGETOS=linux
ARG TARGETARCH=amd64

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -o /out/provider ./cmd/provider

# Assemble the Crossplane package stream (/out/package.yaml).
#
# Crossplane reads a package from ONE file only: the content of the first tar
# entry whose basename is `package.yaml`. It does NOT read `/package/crds/` or
# any other sibling path. The metadata object and every CRD must be documents
# of that single stream. hack/assemble-package-stream.sh produces the same
# stream as `crank xpkg build` and fails the build if a CRD is missing.
RUN sh hack/assemble-package-stream.sh package /out/package.yaml

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /out/provider /usr/local/bin/provider

# Crossplane package metadata + every CRD as one multi-document YAML stream.
# Do not replace this with separate COPY lines for package/crossplane.yaml and
# package/crds/: Crossplane only reads package.yaml, and a metadata-only stream
# installs a ProviderRevision with no CRDs and no per-revision RBAC.
COPY --from=builder /out/package.yaml /package.yaml

USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/provider"]
