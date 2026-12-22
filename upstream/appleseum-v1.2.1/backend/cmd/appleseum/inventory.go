package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"

	"github.com/hyperion-cs/appleseum/applekit/hosting"

	"appleseum/backend/internal/product"
	"appleseum/backend/internal/rawlog"
)

type hostInventory struct {
	hosts          []string
	console        []net.IP
	interfaceNames map[string]string
	// bonjour is this device's Bonjour name; bonjourErr says why it could not be found.
	bonjour         string
	bonjourErr      error
	bonjourFallback bool
	mdnsHost        string
	mdnsWarning     string
}

func inventory(ctx context.Context, o options, ish bool) hostInventory {
	discover := rawlog.Begin("startup discover addresses")
	addresses := hosting.DiscoverAddresses(ctx, o.addresses()...)
	discover()
	rawlog.Log("interface discovery error=%s", rawlog.Error(addresses.InterfaceError))
	for _, route := range addresses.Routes {
		rawlog.Log("route address network=%s destination=%s ip=%s error=%s", route.Network, route.Destination, route.Ip, rawlog.Error(route.Err))
	}
	if addresses.InterfaceError != nil {
		if len(addresses.All) > 1 {
			logWarning("Could not detect network interfaces; using localhost and available IPs")
		} else {
			logWarning("Could not detect network interfaces; using localhost only")
		}
	}
	result := hostInventory{console: addresses.Preferred, interfaceNames: addresses.InterfaceNames}
	hosts := []string{"localhost", "::1"}
	for _, ip := range addresses.All {
		hosts = append(hosts, ip.String())
	}
	if ish && !o.public && o.resolver != hosting.Nip {
		discover := rawlog.Begin("startup discover Bonjour name")
		name, err := hosting.BonjourName(ctx)
		discover()
		rawlog.Log("Bonjour name=%q error=%s", name, rawlog.Error(err))
		applyBonjourDiscovery(o.resolver, name, err, &result)
	}
	result.hosts = (hosting.Config{
		Ish: ish, Public: o.public, LocalHosts: hosts,
		Resolver: o.resolver, BonjourName: result.bonjour,
	}).Hosts()
	return result
}

func applyBonjourDiscovery(resolver hosting.Resolver, name string, err error, result *hostInventory) {
	result.bonjour = name
	if err == nil {
		return
	}
	if resolver == hosting.Auto {
		result.bonjourFallback = true
		rawlog.Log("Bonjour unavailable; falling back to nip.io")
		return
	}
	result.bonjourErr = err
}

func startMdns(ctx context.Context, o options, ish bool, addresses *hostInventory) *hosting.MdnsResponder {
	cfg, ok := mdnsConfigForOptions(o, ish)
	if !ok {
		return nil
	}
	cfg.OnConflict = func(err error) {
		logWarning(fmt.Sprintf("mDNS disabled: %s is already in use on this network", cfg.Host))
		rawlog.Log("mDNS runtime conflict host=%s err=%s", cfg.Host, rawlog.Error(err))
	}
	discover := rawlog.Begin("startup start mDNS responder")
	responder, err := hosting.StartMdns(ctx, cfg)
	discover()
	rawlog.Log("mDNS host=%q error=%s", cfg.Host, rawlog.Error(err))
	if err == nil {
		addresses.mdnsHost = responder.Host()
		if !slices.Contains(addresses.hosts, addresses.mdnsHost) {
			addresses.hosts = append(addresses.hosts, addresses.mdnsHost)
		}
		return responder
	}
	if errors.Is(err, hosting.ErrMdnsNameInUse) {
		addresses.mdnsWarning = fmt.Sprintf("mDNS name %s is already in use on this network; using IP addresses instead.", cfg.Host)
	}
	return nil
}

func mdnsConfigForOptions(o options, ish bool) (hosting.MdnsConfig, bool) {
	if o.public || ish {
		return hosting.MdnsConfig{}, false
	}
	httpIp, httpSpec, httpDual, ok := parseBindAddr(o.http)
	if !ok || (httpSpec && httpIp.IsLoopback()) {
		return hosting.MdnsConfig{}, false
	}
	var bindIp netip.Addr
	ipv4, ipv6 := true, httpDual
	if httpSpec {
		bindIp = httpIp
		ipv4, ipv6 = httpIp.Is4(), httpIp.Is6()
	}
	if o.https != "" {
		httpsIp, httpsSpec, httpsDual, ok := parseBindAddr(o.https)
		if !ok || (httpsSpec && httpsIp.IsLoopback()) {
			return hosting.MdnsConfig{}, false
		}
		if httpSpec && httpsSpec && httpIp != httpsIp {
			return hosting.MdnsConfig{}, false
		}
		if !httpSpec && httpsSpec {
			if !httpDual && httpsIp.Is6() {
				return hosting.MdnsConfig{}, false
			}
			bindIp = httpsIp
			ipv4, ipv6 = httpsIp.Is4(), httpsIp.Is6()
		} else if httpSpec && !httpsSpec {
			if !httpsDual && httpIp.Is6() {
				return hosting.MdnsConfig{}, false
			}
		} else if !httpSpec {
			ipv6 = httpDual && httpsDual
		}
	}
	return hosting.MdnsConfig{
		Host:   product.Name + ".local",
		BindIp: bindIp,
		Ipv4:   ipv4,
		Ipv6:   ipv6,
	}, true
}

func parseBindAddr(address string) (ip netip.Addr, specified, dualStack, ok bool) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return netip.Addr{}, false, false, false
	}
	if host == "" {
		return netip.Addr{}, false, true, true
	}
	parsed, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false, false, false
	}
	parsed = parsed.Unmap()
	if parsed.IsUnspecified() {
		return netip.Addr{}, false, parsed.Is6(), true
	}
	return parsed, true, false, true
}
