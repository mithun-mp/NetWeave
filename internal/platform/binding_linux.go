//go:build linux

package platform

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"

	"netweave.local/netweave/internal/domain"
)

func nativeBindSocket(rc syscall.RawConn, info BoundPathInfo, _ domain.AddressFamily) (BindOptionReport, error) {
	rep := BindOptionReport{OptionName: "SO_BINDTODEVICE"}
	if err := ValidateLinuxDeviceName(info.NativeName); err != nil {
		return rep, err
	}
	var innerErr error
	ctrlErr := rc.Control(func(fd uintptr) {
		rep, innerErr = applyLinuxBindToDevice(int(fd), info.NativeName)
	})
	if ctrlErr != nil {
		if innerErr != nil {
			return rep, innerErr
		}
		return rep, domain.NewError(domain.ErrBindFailed, "RAWCONN_CONTROL_FAILED", "RawConn.Control failed during Linux device binding", ctrlErr)
	}
	return rep, innerErr
}

func applyLinuxBindToDevice(fd int, devName string) (BindOptionReport, error) {
	rep := BindOptionReport{OptionName: "SO_BINDTODEVICE"}
	if err := unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, devName); err != nil {
		return rep, translateLinuxBindError(err)
	}
	rep.Applied = true
	back, gErr := unix.GetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE)
	if gErr != nil {
		rep.ReadbackNote = "readback_unavailable"
		return rep, nil
	}
	// Kernel may return a trailing NUL on some versions.
	if i := len(back); i > 0 && back[i-1] == 0 {
		back = back[:i-1]
	}
	if back == devName {
		rep.ReadbackOK = true
		rep.ReadbackNote = "verified_match"
	} else {
		rep.ReadbackNote = "readback_mismatch"
	}
	return rep, nil
}

func translateLinuxBindError(err error) error {
	switch {
	case errors.Is(err, unix.EPERM), errors.Is(err, unix.EACCES):
		return domain.NewError(domain.ErrPolicyRejected, "BIND_PERMISSION_DENIED", "SO_BINDTODEVICE denied (missing CAP_NET_RAW or unprivileged kernel policy)", err)
	case errors.Is(err, unix.ENODEV):
		return domain.NewError(domain.ErrStaleInterface, "BIND_DEVICE_NOT_FOUND", "target Linux interface no longer exists", err)
	case errors.Is(err, unix.ENOPROTOOPT), errors.Is(err, unix.EOPNOTSUPP):
		return domain.NewError(domain.ErrUnsupportedCapability, "BIND_UNSUPPORTED_OPT", "SO_BINDTODEVICE unsupported by kernel", err)
	case errors.Is(err, unix.EINVAL):
		return domain.NewError(domain.ErrBindFailed, "BIND_EINVAL", "SO_BINDTODEVICE rejected invalid argument or already-bound socket", err)
	default:
		return domain.NewError(domain.ErrBindFailed, "BIND_SO_BINDTODEVICE_FAILED", "SO_BINDTODEVICE failed", err)
	}
}
