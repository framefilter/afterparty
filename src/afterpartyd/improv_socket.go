//go:build !386

package main

import (
	"syscall"
	"unsafe"
)

// Go kennt keine Bluetooth-Adressen: bind und accept direkt.

func btBind(fd int, sa []byte) error {
	if _, _, e := syscall.Syscall(syscall.SYS_BIND, uintptr(fd), uintptr(unsafe.Pointer(&sa[0])), uintptr(len(sa))); e != 0 {
		return e
	}
	return nil
}

func btAccept(l uintptr) (uintptr, syscall.Errno) {
	fd, _, e := syscall.Syscall6(syscall.SYS_ACCEPT4, l, 0, 0, syscall.SOCK_CLOEXEC|syscall.SOCK_NONBLOCK, 0, 0)
	return fd, e
}
