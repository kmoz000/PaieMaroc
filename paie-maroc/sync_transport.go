package main

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// checkSyncTransport refuses to send payroll data (salaries, RIBs) in clear text over
// the internet: plain http is only allowed through WireGuard or to a private LAN
// address (RFC 1918, CGNAT, link-local, loopback, IPv6 ULA); anything else needs https.
func checkSyncTransport(endpoint string, wireGuard bool) error {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return errors.New("adresse de synchronisation invalide")
	}
	if parsed.Scheme == "https" || wireGuard {
		return nil
	}
	if parsed.Scheme != "http" {
		return errors.New("la synchronisation utilise http(s)")
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	if addr, err := netip.ParseAddr(host); err == nil && privateAddress(addr) {
		return nil
	}
	if ips, err := net.LookupIP(host); err == nil && len(ips) > 0 {
		all := true
		for _, ip := range ips {
			if addr, ok := netip.AddrFromSlice(ip); !ok || !privateAddress(addr.Unmap()) {
				all = false
			}
		}
		if all {
			return nil
		}
	}
	return errors.New("synchronisation refusée : utilisez https://, le tunnel WireGuard ou une adresse du réseau local — les salaires et RIB ne doivent pas transiter en clair sur Internet")
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

func privateAddress(addr netip.Addr) bool {
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || cgnat.Contains(addr)
}
