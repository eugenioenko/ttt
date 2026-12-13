package netdns

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func listenUDP(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn.LocalAddr().String()
}

func TestResolverMapsEachRequestedServer(t *testing.T) {
	servers := []string{listenUDP(t), listenUDP(t)}
	r := newResolver(servers)
	dials := []struct{ requested, want string }{
		{"127.0.0.1:53", servers[0]},
		{"127.0.0.1:53", servers[0]},
		{"[::1]:53", servers[1]},
		{"127.0.0.1:53", servers[0]},
		{"[::1]:53", servers[1]},
	}
	for i, d := range dials {
		conn, err := r.Dial(context.Background(), "udp", d.requested)
		if err != nil {
			t.Fatal(err)
		}
		got := conn.RemoteAddr().String()
		_ = conn.Close()
		if got != d.want {
			t.Fatalf("dial %d (%s): got %s, want %s", i, d.requested, got, d.want)
		}
	}
}

func TestParseNameservers(t *testing.T) {
	conf := `# Termux resolv.conf
nameserver 9.9.9.9
search lan
nameserver   2620:fe::fe
nameserver not-an-ip
options ndots:1
`
	got := parseNameservers(strings.NewReader(conf))
	want := []string{"9.9.9.9:53", "[2620:fe::fe]:53"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestServersFromFile(t *testing.T) {
	dir := t.TempDir()
	withServers := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(withServers, []byte("nameserver 9.9.9.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.conf")
	if err := os.WriteFile(empty, []byte("# no servers\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, path string
		want       []string
	}{
		{"listed servers", withServers, []string{"9.9.9.9:53"}},
		{"no servers", empty, fallbackServers},
		{"missing file", filepath.Join(dir, "missing.conf"), fallbackServers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := serversFromFile(tc.path); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
