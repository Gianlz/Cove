//go:build linux

package p2p

import (
	"net"
	"syscall"
)

// setPreferPublic asks the kernel to prefer stable (public) source addresses
// on the socket, which reduces address churn. Best effort.
func setPreferPublic(c *net.UDPConn) {
	raw, err := c.SyscallConn()
	if err != nil {
		return
	}
	const ipv6AddrPreferences = 72 // IPV6_ADDR_PREFERENCES
	const preferSrcPublic = 0x0002 // IPV6_PREFER_SRC_PUBLIC
	raw.Control(func(fd uintptr) {
		syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, ipv6AddrPreferences, preferSrcPublic)
	})
}
