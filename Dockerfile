# syntax=docker/dockerfile:1
# The compiler runs on the builder's own platform and cross-compiles: building
# arm64 under emulation took most of the CI time.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/ ./cmd/ikki ./cmd/ikki-plugin && mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ikki /out/ikki-plugin /
# A new named volume takes the owner of the directory it is mounted on. Without
# this the volume belongs to root and ikki cannot create its database.
COPY --from=build --chown=65532:65532 /out/data /data
ENV IKKI_DATA_DIR=/data IKKI_LISTEN=:8000
VOLUME /data
EXPOSE 8000
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s CMD ["/ikki", "health"]
ENTRYPOINT ["/ikki"]
CMD ["serve"]
