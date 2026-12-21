//go:build !darwin && !linux

package app

import "os"

func fileIdentity(os.FileInfo) string                 { return "" }
func inputLock(dir, id string) (func(), error)        { return lock(id) }
func placeInput(int, string, int, string, bool) error { return os.ErrInvalid }
func privateTemplate(string, os.FileInfo) bool        { return false }
