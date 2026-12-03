// Package pollingdns is a gRPC name resolver that polls DNS at a fixed
// interval.
//
// gRPC's built-in "dns" resolver backs off exponentially (up to 120 seconds,
// not configurable) when a lookup fails or returns no addresses. That makes
// clients slow to notice that a backend has appeared in DNS, for instance
// when a client starts before its upstream is ready. This resolver instead
// keeps polling at a constant interval, including while the result is empty.
package pollingdns

import (
	"context"
	"fmt"
	"log"
	"net"
	"slices"
	"time"

	"google.golang.org/grpc/resolver"
)

// Scheme is the resolver scheme handled by the builder returned from NewBuilder.
const Scheme = "pollingdns"

// DefaultInterval is the polling interval used by the Forti services.
const DefaultInterval = 5 * time.Second

const (
	lookupTimeout = 5 * time.Second
	// minGap limits how often ResolveNow, which gRPC calls whenever a
	// connection attempt fails, can trigger a lookup.
	minGap = time.Second
)

type lookupFunc func(ctx context.Context, host string) ([]string, error)

// Target returns the gRPC target to use for the given "host:port" upstream.
func Target(upstream string) string {
	return Scheme + ":///" + upstream
}

// NewBuilder returns a resolver builder that looks up the target host every
// interval. Register it per connection with grpc.WithResolvers.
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
	host, port, err := net.SplitHostPort(target.Endpoint())
	if err != nil {
		return nil, fmt.Errorf("pollingdns: target %q must be of the form host:port: %w", target.Endpoint(), err)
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
