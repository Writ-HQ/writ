package webhooks

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

// ValidURL checks an endpoint's address and returns it cleaned: https,
// a host, no user name or password, no fragment, at most MaxURLLength.
// A host that is an address on a private network, or localhost, is
// refused here; names are checked again when each delivery connects,
// since a name can point anywhere. allowPrivate (local development only)
// accepts http and private addresses.
func ValidURL(raw string, allowPrivate bool) (string, error) {
	raw = strings.TrimSpace(raw)
	bad := &InvalidError{Field: "url", Message: "url must be an https address, without a user name or password."}
	if raw == "" {
		return "", &InvalidError{Field: "url", Required: true, Message: "url is required."}
	}
	if len(raw) > MaxURLLength || strings.ContainsFunc(raw, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", bad
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return "", bad
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowPrivate {
			return "", bad
		}
	default:
		return "", bad
	}
	host := strings.ToLower(u.Hostname())
	if !allowPrivate {
		if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local") {
			return "", &InvalidError{Field: "url", Message: "url must be an address on the internet."}
		}
		if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil && !Public(ip) {
			return "", &InvalidError{Field: "url", Message: "url must be an address on the internet."}
		}
	}
	return u.String(), nil
}

// carrierNAT is shared address space (RFC 6598), not on the internet.
var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// Public says whether an address is on the internet: not loopback,
// private, link-local (where cloud metadata lives), shared, multicast or
// unspecified.
func Public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() &&
		!ip.IsLinkLocalUnicast() && !carrierNAT.Contains(ip)
}

// errNotAllowed is a connection refused because of where it would go.
var errNotAllowed = errors.New("webhooks: the address is not on the internet")

// dialer returns a dialer that refuses every connection to an address
// that is not Public, checked on the address actually dialled, after the
// name is resolved, so a name pointing inside the network is refused too.
func dialer(allowPrivate bool) *net.Dialer {
	d := &net.Dialer{Timeout: requestTimeout}
	if allowPrivate {
		return d
	}
	d.Control = func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !Public(ap.Addr()) {
			return errNotAllowed
		}
		return nil
	}
	return d
}

// dialContext is the transport's DialContext.
func dialContext(allowPrivate bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return dialer(allowPrivate).DialContext
}
