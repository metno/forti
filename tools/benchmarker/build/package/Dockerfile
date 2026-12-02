FROM golang:1.27.4

COPY go.mod /src/go.mod
COPY go.sum /src/go.sum
WORKDIR /src
RUN go mod download

COPY internal/internalprotocol /src/internal/internalprotocol
COPY tools/benchmarker/internal /src/tools/benchmarker/internal

COPY tools/benchmarker/cmd /src/tools/benchmarker/cmd

WORKDIR /src/tools/benchmarker/cmd/benchmarker
RUN go build


FROM ubuntu:26.04

ENV DEBIAN_FRONTEND=noninteractive
COPY --from=0 /src/tools/benchmarker/cmd/benchmarker/benchmarker /usr/local/bin

USER nobody

ENTRYPOINT [ "/usr/local/bin/benchmarker" ]
