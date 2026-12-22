package netcompat

import "golang.org/x/sys/windows"

func acceptsMappedIpv4(fd uintptr) bool {
	ipv6Only, err := windows.GetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, windows.IPV6_V6ONLY)
	return err == nil && ipv6Only == 0
}
