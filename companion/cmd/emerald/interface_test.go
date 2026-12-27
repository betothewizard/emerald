package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestPrivateIPv4(t *testing.T) {
	var addresses []net.Addr
	for _, s := range []string{"127.0.0.1", "169.254.1.4", "100.64.1.1", "203.0.113.5", "fd00::1"} {
		addresses = append(addresses, &net.IPNet{IP: net.ParseIP(s)})
	}
	if got := privateIPv4(addresses); got != "" {
		t.Fatal(got)
	}
	addresses = append(addresses, &net.IPNet{IP: net.ParseIP("192.168.5.15")})
	if got := privateIPv4(addresses); got != "192.168.5.15" {
		t.Fatal(got)
	}
}

func TestFollowInterfaceRebindsOnlyAfterChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ticks := make(chan time.Time, 1)
	changes := make(chan string, 8)
	complete := make(chan struct{})
	ips := []string{"192.168.1.26", "192.168.1.26", "", "192.168.5.15"}
	go func() {
		defer close(complete)
		followInterface(ctx, ticks, func() string {
			next := ips[0]
			ips = ips[1:]
			return next
		}, func(ctx context.Context, ip string) error {
			changes <- "start " + ip
			<-ctx.Done()
			changes <- "stop " + ip
			return nil
		}, io.Discard)
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-changes:
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting for %q", want)
		}
	}
	expect("start 192.168.1.26")
	ticks <- time.Now()
	ticks <- time.Now()
	expect("stop 192.168.1.26")
	ticks <- time.Now()
	expect("start 192.168.5.15")
	cancel()
	expect("stop 192.168.5.15")
	<-complete
}

func TestLANInterfaceRequiresLANAndPortOnly(t *testing.T) {
	for _, args := range [][]string{{"serve", "--lan-interface", "en0"}, {"serve", "--lan", "--lan-interface", "en0", "--addr", "0.0.0.0:8787"}} {
		if got := run(args, cliDeps{stdout: io.Discard, stderr: io.Discard}); got != 2 {
			t.Fatalf("%v: got %d", args, got)
		}
	}
}
