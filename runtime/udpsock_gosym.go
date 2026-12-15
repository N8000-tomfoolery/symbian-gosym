// gosym: unconnected UDP and a minimal Resolver for TinyGo's net package (copied into gosym's private TinyGo root as
// src/net/udpsock_gosym.go by runtime/tinygo-patches.sh, patch 4). TinyGo's netdev interface has no addresses per
// packet; a netdev that also implements packetNetdev (gosym's Symbian netdev) gets ListenUDP, ReadFrom, WriteTo
// and the Msg variants (no out-of-band data). quic-go (HTTP/3) needs them.

package net

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

type packetNetdev interface {
	SendTo(fd int, buf []byte, to netip.AddrPort, deadline time.Time) (int, error)
	RecvFrom(fd int, buf []byte, deadline time.Time) (int, netip.AddrPort, error)
}

var errNoPacketNetdev = errors.New("net: the netdev has no unconnected UDP (SendTo/RecvFrom)")

// ListenUDP opens an unconnected UDP socket on laddr (nil or port 0: any port).
func ListenUDP(network string, laddr *UDPAddr) (*UDPConn, error) {
	switch network {
	case "udp", "udp4":
	default:
		return nil, &OpError{Op: "listen", Net: network, Err: errors.New("only udp and udp4")}
	}
	if _, ok := netdev.(packetNetdev); !ok {
		return nil, &OpError{Op: "listen", Net: network, Err: errNoPacketNetdev}
	}
	if laddr == nil {
		laddr = &UDPAddr{}
	}
	fd, err := netdev.Socket(_AF_INET, _SOCK_DGRAM, _IPPROTO_UDP)
	if err != nil {
		return nil, err
	}
	lip, _ := netip.AddrFromSlice(laddr.IP)
	if !lip.IsValid() {
		lip = netip.IPv4Unspecified()
	}
	if err := netdev.Bind(fd, netip.AddrPortFrom(lip.Unmap(), uint16(laddr.Port))); err != nil {
		netdev.Close(fd)
		return nil, err
	}
	return &UDPConn{fd: fd, net: network, laddr: laddr}, nil
}

// SetReadBuffer and SetWriteBuffer: the stack's defaults stay (no effect).
func (c *UDPConn) SetReadBuffer(bytes int) error  { return nil }
func (c *UDPConn) SetWriteBuffer(bytes int) error { return nil }

func (c *UDPConn) gosymReadFrom(b []byte) (int, *UDPAddr, error) {
	pd, ok := netdev.(packetNetdev)
	if !ok {
		return 0, nil, errNoPacketNetdev
	}
	n, from, err := pd.RecvFrom(c.fd, b, c.readDeadline)
	if err != nil {
		return 0, nil, &OpError{Op: "read", Net: c.net, Source: c.laddr, Err: err}
	}
	return n, UDPAddrFromAddrPort(from), nil
}

func (c *UDPConn) gosymWriteTo(b []byte, addr Addr) (int, error) {
	pd, ok := netdev.(packetNetdev)
	if !ok {
		return 0, errNoPacketNetdev
	}
	var to netip.AddrPort
	switch a := addr.(type) {
	case *UDPAddr:
		if a == nil {
			return 0, errors.New("net: WriteTo with a nil address")
		}
		to = a.AddrPort()
	case nil:
		if c.raddr == nil {
			return 0, errors.New("net: WriteTo with a nil address")
		}
		to = c.raddr.AddrPort()
	default:
		return 0, errors.New("net: WriteTo needs a *UDPAddr")
	}
	n, err := pd.SendTo(c.fd, b, to, c.writeDeadline)
	if err != nil {
		return 0, &OpError{Op: "write", Net: c.net, Source: c.laddr, Addr: addr, Err: err}
	}
	return n, nil
}

// ---- a minimal Resolver (TinyGo's net has none): one IPv4 address through the netdev's DNS ----

// Resolver looks up names with the netdev (the Symbian netdev: RHostResolver on the phone's connection).
type Resolver struct{}

// DefaultResolver is used by LookupHost and by packages that ask net.DefaultResolver (quic-go's http3).
var DefaultResolver = &Resolver{}

func (r *Resolver) LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	a, err := netdev.GetHostByName(host)
	if err != nil {
		return nil, err // TinyGo's net has no DNSError; the netdev's error (Symbian code) as it is
	}
	return []netip.Addr{a}, nil
}

func (r *Resolver) LookupIPAddr(ctx context.Context, host string) ([]IPAddr, error) {
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	out := make([]IPAddr, len(addrs))
	for i, a := range addrs {
		out[i] = IPAddr{IP: IP(a.AsSlice())}
	}
	return out, nil
}

func (r *Resolver) LookupHost(ctx context.Context, host string) ([]string, error) {
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = a.String()
	}
	return out, nil
}
