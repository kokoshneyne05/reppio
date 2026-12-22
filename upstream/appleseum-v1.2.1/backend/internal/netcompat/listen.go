// Package netcompat provides TCP listener compatibility for Linux environments
// without accept4, primarily iSH on iOS/iPadOS. Other platforms use net.Listen
// unchanged.
package netcompat

import (
	"net"
	"strconv"
	"syscall"
)

// Listen is net.Listen with an automatic Linux TCP accept4 fallback.
func Listen(network, address string) (net.Listener, error) {
	listener, err := net.Listen(network, address)
	if err != nil {
		return nil, err
	}
	return wrapListener(listener), nil
}

// BoundAddresses formats the socket address and includes the IPv4 wildcard
// when an IPv6 wildcard socket also accepts IPv4 connections.
func BoundAddresses(listener net.Listener) string {
	bound := listener.Addr()
	address, ok := bound.(*net.TCPAddr)
	if !ok || !address.IP.Equal(net.IPv6zero) {
		return bound.String()
	}
	socket, ok := listener.(syscall.Conn)
	if !ok {
		return bound.String()
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return bound.String()
	}
	var acceptsIpv4 bool
	if err := raw.Control(func(fd uintptr) {
		acceptsIpv4 = acceptsMappedIpv4(fd)
	}); err != nil || !acceptsIpv4 {
		return bound.String()
	}
	return net.JoinHostPort("0.0.0.0", strconv.Itoa(address.Port)) + ", " + bound.String()
}
