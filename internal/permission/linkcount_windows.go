//go:build windows

package permission

import (
	"io/fs"
	"syscall"
)

// linkCount is how many names the file at p has: more than one when it is
// hard linked. Windows keeps the count with the open file, not with what
// os.Stat returns. It is 1 when the file cannot be asked.
func linkCount(p string, fi fs.FileInfo) uint64 {
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return 1
	}
	h, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 1
	}
	defer syscall.CloseHandle(h)
	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &d); err != nil {
		return 1
	}
	return uint64(d.NumberOfLinks)
}
