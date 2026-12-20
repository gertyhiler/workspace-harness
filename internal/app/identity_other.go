//go:build !darwin && !linux

package app

import "os"

func fileIdentity(os.FileInfo) string          { return "" }
func inputLock(dir, id string) (func(), error) { return lock(id) }
