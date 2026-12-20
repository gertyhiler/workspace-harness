package app

import "golang.org/x/sys/unix"

func placeInput(from int, name string, to int, dest string, create bool) error {
	if create {
		return unix.RenameatxNp(from, name, to, dest, unix.RENAME_EXCL)
	}
	return unix.Renameat(from, name, to, dest)
}
