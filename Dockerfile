# syntax=docker/dockerfile:1

# ---- build ----
FROM golang:1.24-alpine AS build
WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY *.go ./
# Static binary: no libc dependency, runs on scratch/distroless.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/letterboxd-radarr .

# ---- runtime ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/letterboxd-radarr /letterboxd-radarr

USER nonroot:nonroot
EXPOSE 8667
ENV PORT=8667

# Distroless has no shell, so no HEALTHCHECK CMD here; compose/monitoring health
# checks hit /healthz over HTTP instead.
ENTRYPOINT ["/letterboxd-radarr"]
