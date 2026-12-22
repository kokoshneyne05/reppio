//go:build !windows

package netcompat

import "golang.org/x/sys/unix"

func acceptsMappedIpv4(fd uintptr) bool {
	ipv6Only, err := unix.GetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_V6ONLY)
	return err == nil && ipv6Only == 0
}
