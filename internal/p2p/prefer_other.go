//go:build !linux

package p2p

import "net"

func setPreferPublic(*net.UDPConn) {}
