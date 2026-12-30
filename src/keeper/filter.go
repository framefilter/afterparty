package main

import (
	"encoding/hex"
	"errors"
	"syscall"
	"unsafe"
)

// filterTable asks the kernel for the size and the entry points of the packet filter's table (IPT_SO_GET_INFO, what
// iptables asks first). It differs as soon as somebody removes or adds a rule or a chain. No program is started for it.
func filterTable() (string, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.IPPROTO_RAW)
	if err != nil {
		return "", err
	}
	defer syscall.Close(fd)
	const getInfo = 64
	var info [84]byte // struct ipt_getinfo: name[32], valid_hooks, hook_entry[5], underflow[5], num_entries, size
	copy(info[:], "filter")
	size := uint32(len(info))
	_, _, e := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(fd), syscall.IPPROTO_IP, getInfo,
		uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&size)), 0)
	if e != 0 {
		return "", e
	}
	if int(size) != len(info) {
		return "", errors.New("unexpected answer about the packet filter")
	}
	return hex.EncodeToString(info[32:]), nil
}
