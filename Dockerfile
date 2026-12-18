# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/ikki ./cmd/ikki

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ikki /ikki
ENV IKKI_DATA_DIR=/data IKKI_LISTEN=:8000
VOLUME /data
EXPOSE 8000
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s CMD ["/ikki", "health"]
ENTRYPOINT ["/ikki"]
CMD ["serve"]
