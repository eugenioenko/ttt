package netdns

import (
	"context"
	"net"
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

func TestResolverRotatesServers(t *testing.T) {
	servers := []string{listenUDP(t), listenUDP(t)}
	r := newResolver(servers)
	want := []string{servers[0], servers[1], servers[0]}
	for i, w := range want {
		conn, err := r.Dial(context.Background(), "udp", "127.0.0.1:53")
		if err != nil {
			t.Fatal(err)
		}
		got := conn.RemoteAddr().String()
		_ = conn.Close()
		if got != w {
			t.Fatalf("dial %d: got %s, want %s", i, got, w)
		}
	}
}

func TestConfigureTermuxOutsideTermux(t *testing.T) {
	t.Setenv("TERMUX_VERSION", "")
	before := net.DefaultResolver
	ConfigureTermux()
	if net.DefaultResolver != before {
		t.Fatal("resolver replaced outside Termux")
	}
}

func TestConfigureTermuxInTermux(t *testing.T) {
	t.Setenv("TERMUX_VERSION", "0.118.3")
	before := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = before })
	ConfigureTermux()
	replaced := net.DefaultResolver != before
	if replaced == cgoEnabled {
		t.Fatalf("cgo=%v: resolver replaced=%v", cgoEnabled, replaced)
	}
}
