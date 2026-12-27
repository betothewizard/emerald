package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"
)

// Follow DHCP on the selected LAN only. A disconnected interface must never
// turn an empty host into a wildcard listener on the VPN or other adapters.
func privateIPv4(addrs []net.Addr) string {
	for _, addr := range addrs {
		ip, ok := addr.(*net.IPNet)
		if ok && ip.IP.To4() != nil && ip.IP.IsPrivate() {
			return ip.IP.String()
		}
	}
	return ""
}

func interfaceIPv4(name string) string {
	iface, err := net.InterfaceByName(name)
	if err != nil || iface.Flags&net.FlagUp == 0 {
		return ""
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return ""
	}
	return privateIPv4(addrs)
}

func startListener(ctx context.Context, ip string, serve func(context.Context, string) error) (context.CancelFunc, <-chan error) {
	child, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- serve(child, ip) }()
	return cancel, done
}

func followInterface(ctx context.Context, ticks <-chan time.Time, address func() string,
	serve func(context.Context, string) error, log io.Writer) {
	var current string
	var cancel context.CancelFunc
	var done <-chan error
	stop := func() {
		if done != nil {
			cancel()
			<-done
			done = nil
		}
	}
	defer stop()
	for ctx.Err() == nil {
		if ip := address(); ip != current {
			stop()
			current = ip
			if ip != "" {
				cancel, done = startListener(ctx, ip, serve)
			}
		}
		select {
		case <-ctx.Done():
			return
		case err := <-done:
			cancel()
			done, current = nil, ""
			if err != nil {
				fmt.Fprintf(log, "emerald LAN listener: %v; retrying\n", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticks:
			}
		case <-ticks:
		}
	}
}
