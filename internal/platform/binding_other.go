//go:build !windows && !linux

package platform

import (
	"syscall"

	"netweave.local/netweave/internal/domain"
)

func nativeBindSocket(_ syscall.RawConn, _ BoundPathInfo, _ domain.AddressFamily) (BindOptionReport, error) {
	return BindOptionReport{}, domain.NewError(domain.ErrUnsupportedCapability, "BIND_UNSUPPORTED_OS", "interface-specific socket binding is unsupported on this operating system", nil)
}
