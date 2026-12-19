# Keep the Go version in step with the go directive in go.mod.
FROM docker.io/library/golang:1.27.3 AS build
WORKDIR /src
# The golang image pins GOTOOLCHAIN=local, which fails the build when go.mod asks for a
# newer Go than the tag above. auto downloads that toolchain instead.
ENV GOTOOLCHAIN=auto

# Modules are copied first so a source-only change reuses the downloaded layer.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
# CGO is off so the binary is static and runs on an image with no libc.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
# A published port cannot reach a loopback listener inside the container. There is no
# authentication, so limit who can connect when publishing: -p 127.0.0.1:8080:8080
# A wider binding would also drop the Host check that stops DNS rebinding, so require it.
ENV BIND_HOST=0.0.0.0 REQUIRE_LOOPBACK_HOST=true
EXPOSE 8080
# Exec form, so SIGTERM reaches the server and it shuts down gracefully.
ENTRYPOINT ["/api"]
