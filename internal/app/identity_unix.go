//go:build darwin || linux

package app

import (
	"fmt"
	"os"
	"syscall"
)

func fileIdentity(f os.FileInfo) string {
	st := f.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d-%d", st.Dev, st.Ino)
}

// Kernel locks release on process death, including a killed checkout hook.
func inputLock(dir, id string) (func(), error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(dir+"/"+id+".lock", os.O_RDWR|os.O_CREATE, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("input writer busy")
	}
	return func() { f.Close() }, nil
}
