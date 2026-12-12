package listener

import (
	"net"
	"testing"
)

func TestLoopbackPolicy(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0", "127.2.0.1:80"} {
		if !local(addr) {
			t.Errorf("expected loopback %s", addr)
		}
	}
	for _, addr := range []string{"", ":0", "0.0.0.0:0", "[::]:0", "192.168.1.1:0", "localhost:0"} {
		if local(addr) {
			t.Errorf("unexpected loopback %s", addr)
		}
	}
	// Invalid network prevents any socket creation even if the guard regresses.
	if _, err := Listen("invalid", ":0"); err != errNonLocal {
		t.Fatal(err)
	}
	if _, err := ListenPacket("invalid", ":0"); err != errNonLocal {
		t.Fatal(err)
	}
	for _, addr := range []*net.UDPAddr{nil, {}, {IP: net.IPv4zero}} {
		if _, err := ListenUDP("invalid", addr); err != errNonLocal {
			t.Fatal(err)
		}
	}
	if _, err := ListenMulticastUDP("invalid", nil, nil); err != errNonLocal {
		t.Fatal(err)
	}
}
