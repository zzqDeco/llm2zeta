package domain

import "net"

var nonPublicCIDRs = mustParseCIDRs([]string{
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",     // CGNAT (RFC 6598)
	"127.0.0.0/8",       // IPv4 loopback
	"169.254.0.0/16",    // Link-local & cloud metadata
	"172.16.0.0/12",     // RFC 1918
	"192.0.0.0/24",      // IETF protocol assignments
	"192.0.2.0/24",      // TEST-NET-1
	"192.168.0.0/16",    // RFC 1918
	"198.18.0.0/15",     // Benchmarking
	"198.51.100.0/24",   // TEST-NET-2
	"203.0.113.0/24",    // TEST-NET-3
	"224.0.0.0/4",       // Multicast
	"240.0.0.0/4",       // Reserved & broadcast
	"::/128",            // IPv6 unspecified
	"::1/128",           // IPv6 loopback
	"64:ff9b::/96",      // NAT64 well-known prefix
	"100::/64",          // Discard-only
	"2001:db8::/32",     // Documentation
	"fc00::/7",          // Unique local
	"fe80::/10",         // Link-local
	"ff00::/8",          // Multicast
})

func mustParseCIDRs(raw []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(raw))
	for _, s := range raw {
		_, cidr, err := net.ParseCIDR(s)
		if err != nil {
			panic("invalid CIDR: " + s)
		}
		out = append(out, cidr)
	}
	return out
}

// IsPublicIP reports whether ip is a globally routable public unicast IP address.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, cidr := range nonPublicCIDRs {
		if cidr.Contains(ip) {
			return false
		}
	}
	return true
}
