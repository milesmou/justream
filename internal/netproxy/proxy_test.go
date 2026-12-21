package netproxy

import (
	"testing"
	"time"
)

func TestSharedTransportReused(t *testing.T) {
	t1 := SharedTransport()
	t2 := SharedTransport()
	if t1 == nil || t1 != t2 {
		t.Fatalf("SharedTransport() did not return singleton transport: %p vs %p", t1, t2)
	}
	if t1.Proxy != nil {
		t.Fatal("SharedTransport().Proxy must stay nil for direct connections")
	}
	if t1.MaxIdleConns < 32 {
		t.Fatalf("SharedTransport().MaxIdleConns = %d, want >= 32", t1.MaxIdleConns)
	}
	c1 := SharedClient(5 * time.Second)
	c2 := SharedClient(15 * time.Second)
	if c1.Transport != t1 || c2.Transport != t1 {
		t.Fatal("SharedClient must share SharedTransport")
	}
	if c1.Timeout != 5*time.Second || c2.Timeout != 15*time.Second {
		t.Fatalf("SharedClient timeouts = %v, %v", c1.Timeout, c2.Timeout)
	}
}
