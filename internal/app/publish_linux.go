package app

import "golang.org/x/sys/unix"

func placeInput(from int, name string, to int, dest string, create bool) error {
	if create {
		return unix.Renameat2(from, name, to, dest, unix.RENAME_NOREPLACE)
	}
	return unix.Renameat(from, name, to, dest)
}
