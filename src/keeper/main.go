// keeper starts the speaker's services and starts them again when they end. It replaces the part of the 30-second shell
// check that did this: that one started many small programs in every pass, and on this kernel starting programs can stall
// for seconds. keeper stays running, hears of a service's end from the kernel, and starts nothing but services.
//
// It is a program of its own, apart from afterpartyd, because it must be able to restart that one. The hook starts it and
// it ends with the hook, leaving the services running: every updater, also an older one, stops the hook first, and then
// nothing may start services again. The next keeper (or an older hook) takes over what runs from the files in /run.
package main

import (
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

func init() {
	// The kernel ties the parent-death signal to this thread; locked, it lives as long as the process
	runtime.LockOSThread()
	syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_PDEATHSIG, uintptr(syscall.SIGTERM), 0)
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	log.SetFlags(0)
	parent := os.Getppid()
	wake := make(chan os.Signal, 1)
	signal.Notify(wake, syscall.SIGUSR1)
	if parent == 1 {
		log.Fatal("keeper: started without the hook")
	}
	k := newKeeper(env("AFTERPARTY_DIR", "/data/afterparty"), env("AFTERPARTY_RUN", "/run"), env("UPTIME_FILE", "/proc/uptime"))
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-stop
		k.quit() // at once, also in the middle of a round: an updater is stopping everything
	}()
	w := newWatcher(k, "")
	k.passed.Store(int64(k.uptime()))
	go func() {
		for range time.Tick(5 * time.Second) {
			if k.hangs() {
				k.logf("keeper: hangs for over %d s - ending, the hook starts a new one", stuck)
				os.Exit(1)
			}
		}
	}()
	go w.loop() // apart from the services: a step that hangs must not keep music from starting again
	k.pass()
	second := time.NewTicker(time.Second)
	defer second.Stop()
	for n := 1; ; {
		select {
		case <-wake:
			w.poke()
			k.pass()
		case pid := <-k.ended:
			delete(k.children, pid)
			k.pass()
		case <-second.C:
			if os.Getppid() != parent || exists(filepath.Join(k.dir, "disable-hook")) { // in case the signal did not arrive
				k.quit()
			}
			if n++; n%passEvery == 0 || k.due() {
				k.pass()
			}
		}
	}
}
