//go:build android && !cgo

package netdns

import (
	"net"
	"os"
	"path/filepath"
)

const termuxPrefix = "/data/data/com.termux/files/usr"

func configure() {
	prefix := os.Getenv("PREFIX")
	if prefix == "" {
		prefix = termuxPrefix
	}
	net.DefaultResolver = newResolver(serversFromFile(filepath.Join(prefix, "etc", "resolv.conf")))
}
