FROM golang:1.27.4

COPY go.mod /src/go.mod
COPY go.sum /src/go.sum
WORKDIR /src
RUN go mod download

COPY internal/internalprotocol /src/internal/internalprotocol
COPY internal/pollingdns /src/internal/pollingdns
COPY moxfrontend/internal /src/moxfrontend/internal

RUN go test ./...

COPY moxfrontend/cmd /src/moxfrontend/cmd

WORKDIR /src/moxfrontend/cmd/moxfrontend
RUN go build


FROM ubuntu:26.04

ENV DEBIAN_FRONTEND=noninteractive

EXPOSE 8080

COPY --from=0 /src/moxfrontend/cmd/moxfrontend/moxfrontend /usr/local/bin

USER nobody

ENTRYPOINT [ "/usr/local/bin/moxfrontend" ]
