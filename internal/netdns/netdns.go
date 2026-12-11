package netdns

import (
	"context"
	"net"
	"os"
	"sync"
)

var termuxServers = []string{"1.1.1.1:53", "8.8.8.8:53"}

// ConfigureTermux points Go's resolver at public DNS servers in Termux builds
// without cgo. Go's own resolver reads /etc/resolv.conf, which Android lacks,
// and falls back to a loopback server that is not there (golang/go#8877).
// Builds with cgo use Android's resolver and are left alone.
func ConfigureTermux() {
	if cgoEnabled || os.Getenv("TERMUX_VERSION") == "" {
		return
	}
	net.DefaultResolver = newResolver(termuxServers)
}

// newResolver maps each server Go's resolver asks for to one of servers, in
// the order Go first asks for them. Go retries a question by walking its own
// server list, so the mapping gives every question its own failover path.
func newResolver(servers []string) *net.Resolver {
	var mu sync.Mutex
	assigned := map[string]string{}
	pick := func(addr string) string {
		mu.Lock()
		defer mu.Unlock()
		server, ok := assigned[addr]
		if !ok {
			server = servers[len(assigned)%len(servers)]
			assigned[addr] = server
		}
		return server
	}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, pick(addr))
		},
	}
}
