package main

import (
	"errors"
	"net"
)

// Keep the existing default for containers; permit explicit IPv4 loopback for local rehearsal.
func f13ListenAddress(host, port string) (string, error) {
	if host != "" && host != "127.0.0.1" {
		return "", errors.New("HTTP_BIND_HOST must be empty or 127.0.0.1")
	}
	return net.JoinHostPort(host, port), nil
}
