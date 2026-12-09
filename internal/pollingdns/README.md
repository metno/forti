# pollingdns

A gRPC name resolver that polls DNS at a fixed interval (5s).

## Problem

gRPC's built-in `dns` resolver backs off exponentially, up to 120 seconds and
not configurable, when a lookup fails or returns no addresses. In Kubernetes a
headless Service has no DNS records until its pods are ready, so a client that
starts before its upstream can take minutes to notice that the upstream has
appeared. Meanwhile calls fail with `no children to pick from`.

`pollingdns` keeps looking up the host every 5 seconds, including while the
result is empty, so the upstream is picked up shortly after it appears in DNS.
It also re-resolves when gRPC asks for it after a failed connection (at most
once per second).

## Usage

Importing the package registers the resolver globally, so a `main` package that
wants it needs a blank import:

```go
import _ "github.com/metno/forti/internal/pollingdns"
```

Then opt in by using the `pollingdns` scheme in the `-upstream` flag:

```
-upstream pollingdns:///rawdataforecaster:5052
```

Targets without the scheme, such as `rawdataforecaster:5052` or
`dns:///rawdataforecaster:5052`, keep using gRPC's built-in resolvers.

The target must be exactly `pollingdns:///host:port`. gRPC builds resolvers
lazily, so a malformed target is not reported at startup but as failing RPCs,
with a message from this package.

## Limits

- DNS caches (CoreDNS defaults to about 30s) still delay discovery. Polling
  faster does not bypass them.
- The interval is fixed. Use `NewBuilder` with `grpc.WithResolvers` for a
  different one.
