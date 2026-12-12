// Package listener keeps production LAN services on loopback during go test.
// Reject before binding, even when a test reaches the service indirectly.
package listener

import (
	"errors"
	"net"
	"testing"
)

var errNonLocal = errors.New("unit tests may listen only on loopback")

func local(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

func Listen(network, addr string) (net.Listener, error) {
	if testing.Testing() && !local(addr) {
		return nil, errNonLocal
	}
	return net.Listen(network, addr)
}

func ListenPacket(network, addr string) (net.PacketConn, error) {
	if testing.Testing() && !local(addr) {
		return nil, errNonLocal
	}
	return net.ListenPacket(network, addr)
}

func ListenUDP(network string, addr *net.UDPAddr) (*net.UDPConn, error) {
	if testing.Testing() && (addr == nil || !addr.IP.IsLoopback()) {
		return nil, errNonLocal
	}
	return net.ListenUDP(network, addr)
}

func ListenMulticastUDP(network string, iface *net.Interface, addr *net.UDPAddr) (*net.UDPConn, error) {
	if testing.Testing() {
		return nil, errNonLocal
	}
	return net.ListenMulticastUDP(network, iface, addr)
}
