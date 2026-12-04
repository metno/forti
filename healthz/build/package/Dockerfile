FROM golang:1.27.4

COPY go.mod /src/go.mod
COPY go.sum /src/go.sum
WORKDIR /src
RUN go mod download

COPY jsonfrontend/pkg/ /src/jsonfrontend/pkg/
COPY internal/internalprotocol /src/internal/internalprotocol
COPY internal/pollingdns /src/internal/pollingdns

COPY healthz /src/healthz

RUN go test /src/healthz/...

WORKDIR /src/healthz/cmd/healthz

RUN go build

FROM ubuntu:26.04

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates

RUN useradd -ms /bin/bash forti
USER forti

COPY --from=0 /src/healthz/cmd/healthz/healthz /usr/local/bin/

EXPOSE 8080

USER nobody

ENTRYPOINT [ "/usr/local/bin/healthz", "-run-server"]
