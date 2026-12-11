package netdns

import (
	"context"
	"net"
	"os"
	"sync/atomic"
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

func newResolver(servers []string) *net.Resolver {
	var next atomic.Uint32
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			addr := servers[int(next.Add(1)-1)%len(servers)]
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
	}
}
