package netdns

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
)

var fallbackServers = []string{"1.1.1.1:53", "8.8.8.8:53"}

// Configure replaces Go's resolver on Android builds without cgo, where Go
// reads the missing /etc/resolv.conf and falls back to a loopback server that
// is not there (golang/go#8877). Other builds are left alone.
func Configure() {
	configure()
}

func serversFromFile(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return fallbackServers
	}
	defer func() { _ = f.Close() }()
	if servers := parseNameservers(f); len(servers) > 0 {
		return servers
	}
	return fallbackServers
}

func parseNameservers(r io.Reader) []string {
	var servers []string
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		addr, err := netip.ParseAddr(fields[1])
		if err != nil {
			continue
		}
		servers = append(servers, netip.AddrPortFrom(addr, 53).String())
	}
	return servers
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
