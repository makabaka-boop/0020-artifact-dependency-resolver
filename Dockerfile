# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM golang:1.22-alpine AS build
WORKDIR /src

RUN apk add --no-cache ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# Create the data directory owned by the nonroot uid (65532) used in the
# distroless runtime image so the app can write blobs.
RUN mkdir -p /out/data && chown 65532:65532 /out/data

# ---- Runtime stage ----
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app

COPY --from=build --chown=65532:65532 /out/server /app/server
COPY --from=build --chown=65532:65532 /out/data /app/data
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

ENV PORT=8080
ENV STORAGE_DIR=/app/data

USER nonroot:nonroot

EXPOSE 8080

ENTRYPOINT ["/app/server"]
