package pollingdns

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/resolver"
)

type fakeClientConn struct {
	resolver.ClientConn
	states chan resolver.State
}

func (c *fakeClientConn) UpdateState(s resolver.State) error {
	if len(s.Addresses) == 0 {
		return errors.New("bad resolver state")
	}
	c.states <- s
	return nil
}

func (c *fakeClientConn) ReportError(error) {}

func TestKeepsPollingUntilHostAppears(t *testing.T) {
	var calls atomic.Int32
	lookup := func(_ context.Context, host string) ([]string, error) {
		if host != "backend" {
			t.Errorf("unexpected host %q", host)
		}
		switch calls.Add(1) {
		case 1:
			return nil, errors.New("no such host")
		case 2:
			return nil, nil
		default:
			return []string{"10.0.0.2", "10.0.0.1"}, nil
		}
	}

	cc := &fakeClientConn{states: make(chan resolver.State, 10)}
	target := resolver.Target{URL: url.URL{Scheme: Scheme, Path: "/backend:5052"}}
	r, err := newBuilder(10*time.Millisecond, lookup).Build(target, cc, resolver.BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	select {
	case s := <-cc.states:
		if len(s.Addresses) != 2 || s.Addresses[0].Addr != "10.0.0.1:5052" || s.Addresses[1].Addr != "10.0.0.2:5052" {
			t.Errorf("unexpected addresses: %v", s.Addresses)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for resolver state")
	}

	// Unchanged results must not be pushed again.
	select {
	case s := <-cc.states:
		t.Errorf("unexpected repeated update: %v", s)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestResolveNowTriggersLookup(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	lookup := func(context.Context, string) ([]string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		return []string{"10.0.0.1"}, nil
	}

	cc := &fakeClientConn{states: make(chan resolver.State, 10)}
	target := resolver.Target{URL: url.URL{Scheme: Scheme, Path: "/backend:5052"}}
	r, err := newBuilder(time.Hour, lookup).Build(target, cc, resolver.BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	<-cc.states
	r.ResolveNow(resolver.ResolveNowOptions{})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := calls
		mu.Unlock()
		if n >= 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("ResolveNow did not trigger a new lookup")
}

func TestRegisteredGlobally(t *testing.T) {
	if resolver.Get(Scheme) == nil {
		t.Fatalf("no resolver registered for scheme %q", Scheme)
	}
}

func TestValidate(t *testing.T) {
	for _, upstream := range []string{
		"pollingdns:///backend:5052",
		"pollingdns:///10.0.0.1:5052",
		"pollingdns:///[::1]:5052",
		// Other schemes and plain targets are left to gRPC's own resolvers.
		"backend:5052",
		"dns:///backend:5052",
		"passthrough:///backend:5052",
	} {
		if err := Validate(upstream); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", upstream, err)
		}
	}

	for _, upstream := range []string{
		"pollingdns:///backend",
		"pollingdns:///backend:",
		"pollingdns:///:5052",
		"pollingdns:///",
		"pollingdns:///dns:///backend:5052",
		"pollingdns://8.8.8.8/backend:5052",
		"pollingdns:backend:5052",
	} {
		if err := Validate(upstream); err == nil {
			t.Errorf("Validate(%q) = nil, want error", upstream)
		}
	}
}

func TestBuildRejectsTargetWithScheme(t *testing.T) {
	for _, endpoint := range []string{"dns:///backend:5052", "dns://8.8.8.8/backend:5052", "passthrough:///backend:5052"} {
		target := resolver.Target{URL: url.URL{Scheme: Scheme, Path: "/" + endpoint}}
		if _, err := newBuilder(time.Second, nil).Build(target, &fakeClientConn{}, resolver.BuildOptions{}); err == nil {
			t.Errorf("expected error for %q", endpoint)
		}
	}
}

func TestBuildRejectsTargetWithoutPort(t *testing.T) {
	target := resolver.Target{URL: url.URL{Scheme: Scheme, Path: "/backend"}}
	if _, err := newBuilder(time.Second, nil).Build(target, &fakeClientConn{}, resolver.BuildOptions{}); err == nil {
		t.Fatal("expected error")
	}
}
