FROM golang:1.26.12 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/contextport ./cmd/contextport

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/contextport /contextport
ENV CONTEXTPORT_LISTEN_ADDR=0.0.0.0:8080 \
    CONTEXTPORT_DATA_DIR=/tmp/contextport \
    CONTEXTPORT_DATABASE_PATH=/tmp/contextport/contextport.db
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/contextport"]
