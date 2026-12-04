// Package pollingdns is a gRPC name resolver that polls DNS at a fixed
// interval.
//
// gRPC's built-in "dns" resolver backs off exponentially (up to 120 seconds,
// not configurable) when a lookup fails or returns no addresses. That makes
// clients slow to notice that a backend has appeared in DNS, for instance
// when a client starts before its upstream is ready. This resolver instead
// keeps polling at a constant interval, including while the result is empty.
//
// Importing this package registers the resolver globally under the scheme
// "pollingdns". Opt in by using a target of the form
// "pollingdns:///host:port". Targets without this scheme, such as plain
// "host:port" or "dns:///host:port", keep using gRPC's built-in resolvers.
package pollingdns

import (
	"context"
	"fmt"
	"log"
	"net"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc/resolver"
)

// Scheme is the resolver scheme handled by the builder returned from NewBuilder.
const Scheme = "pollingdns"

// DefaultInterval is the polling interval of the globally registered resolver.
const DefaultInterval = 5 * time.Second

func init() {
	resolver.Register(NewBuilder(DefaultInterval))
}

const (
	lookupTimeout = 5 * time.Second
	// minGap limits how often ResolveNow, which gRPC calls whenever a
	// connection attempt fails, can trigger a lookup.
	minGap = time.Second
)

type lookupFunc func(ctx context.Context, host string) ([]string, error)

// Validate checks an upstream target for use with grpc.NewClient. Targets
// that do not use the pollingdns scheme are not this package's concern and
// are accepted. Targets that do must be exactly "pollingdns:///host:port".
//
// grpc.NewClient builds resolvers lazily, so without this check a malformed
// target only shows up as failing RPCs. Call it at startup to fail fast.
func Validate(upstream string) error {
	rest, ok := strings.CutPrefix(upstream, Scheme+":///")
	if !ok {
		if strings.HasPrefix(upstream, Scheme+":") {
			return fmt.Errorf("pollingdns: upstream %q must be of the form %s:///host:port", upstream, Scheme)
		}
		return nil
	}
	_, _, err := splitUpstream(rest)
	return err
}

// splitUpstream validates a plain "host:port" upstream and returns its parts.
func splitUpstream(upstream string) (host, port string, err error) {
	if strings.Contains(upstream, "://") {
		return "", "", fmt.Errorf("pollingdns: upstream %q must not include a scheme such as dns:///; use plain host:port", upstream)
	}
	host, port, err = net.SplitHostPort(upstream)
	if err != nil {
		return "", "", fmt.Errorf("pollingdns: upstream %q must be of the form host:port: %w", upstream, err)
	}
	if host == "" || port == "" {
		return "", "", fmt.Errorf("pollingdns: upstream %q must have both host and port", upstream)
	}
	return host, port, nil
}

// NewBuilder returns a resolver builder that looks up the target host every
// interval. It is registered globally with DefaultInterval on import; use this
// to build one with another interval, for use with grpc.WithResolvers.
func NewBuilder(interval time.Duration) resolver.Builder {
	return newBuilder(interval, net.DefaultResolver.LookupHost)
}

func newBuilder(interval time.Duration, lookup lookupFunc) resolver.Builder {
	return &builder{interval: interval, lookup: lookup}
}

type builder struct {
	interval time.Duration
	lookup   lookupFunc
}

func (b *builder) Scheme() string { return Scheme }

func (b *builder) Build(target resolver.Target, cc resolver.ClientConn, _ resolver.BuildOptions) (resolver.Resolver, error) {
	host, port, err := splitUpstream(target.Endpoint())
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	r := &pollingResolver{
		host:     host,
		port:     port,
		interval: b.interval,
		lookup:   b.lookup,
		cc:       cc,
		ctx:      ctx,
		cancel:   cancel,
		rn:       make(chan struct{}, 1),
		done:     make(chan struct{}),
	}
	go r.run()
	return r, nil
}

type pollingResolver struct {
	host, port string
	interval   time.Duration
	lookup     lookupFunc
	cc         resolver.ClientConn

	ctx    context.Context
	cancel context.CancelFunc
	rn     chan struct{}
	done   chan struct{}

	// applied holds the addresses most recently accepted by the ClientConn.
	// Only accessed from run.
	applied []string
}

func (r *pollingResolver) ResolveNow(resolver.ResolveNowOptions) {
	select {
	case r.rn <- struct{}{}:
	default:
	}
}

func (r *pollingResolver) Close() {
	r.cancel()
	<-r.done
}

func (r *pollingResolver) run() {
	defer close(r.done)

	gap := min(minGap, r.interval)
	for {
		last := time.Now()
		r.resolve()

		timer := time.NewTimer(r.interval)
		select {
		case <-r.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-r.rn:
			timer.Stop()
			if !r.sleep(gap - time.Since(last)) {
				return
			}
		}
	}
}

// sleep waits for d and reports whether the resolver is still open.
func (r *pollingResolver) sleep(d time.Duration) bool {
	if d <= 0 {
		return r.ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-r.ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (r *pollingResolver) resolve() {
	ctx, cancel := context.WithTimeout(r.ctx, lookupTimeout)
	defer cancel()

	hosts, err := r.lookup(ctx, r.host)
	if err != nil {
		if r.ctx.Err() == nil {
			r.cc.ReportError(err)
		}
		return
	}

	slices.Sort(hosts)
	if len(hosts) > 0 && slices.Equal(hosts, r.applied) {
		return
	}

	state := resolver.State{Addresses: make([]resolver.Address, 0, len(hosts))}
	for _, h := range hosts {
		state.Addresses = append(state.Addresses, resolver.Address{Addr: net.JoinHostPort(h, r.port)})
	}

	// An empty address list is rejected by the load balancer. That is expected
	// while the backend is not yet in DNS; we simply try again next interval.
	if err := r.cc.UpdateState(state); err != nil {
		r.applied = nil
		return
	}
	r.applied = hosts
	log.Printf("pollingdns: %s resolved to %v", r.host, hosts)
}
