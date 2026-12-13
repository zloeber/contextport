FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -o /out/contextport ./cmd/contextport

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/contextport /contextport
EXPOSE 8080
ENTRYPOINT ["/contextport"]
