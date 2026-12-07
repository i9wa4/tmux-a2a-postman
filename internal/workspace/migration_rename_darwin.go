//go:build darwin

package workspace

import "golang.org/x/sys/unix"

func renameMigrationNoReplace(from, to string) error {
	return unix.RenameatxNp(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_EXCL)
}
