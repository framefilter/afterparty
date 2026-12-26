package main

import "syscall"

// 386 hat für diese Aufrufe keine eigenen Nummern. Kein Zielgerät ist ein 386; nur Tests laufen so, um 32 bit zu prüfen.

func btBind(int, []byte) error { return syscall.ENOSYS }

func btAccept(uintptr) (uintptr, syscall.Errno) { return 0, syscall.ENOSYS }
