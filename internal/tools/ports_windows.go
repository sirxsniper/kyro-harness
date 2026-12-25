//go:build windows

package tools

import (
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// listenersCheap: the system's tables are read in a moment.
const listenersCheap = true

// listeners lists the TCP ports listened on at this computer, each with
// its process, from the system's own tables (IPv4 and IPv6).
func listeners(pids []int) []listener {
	const tcpTableOwnerPIDListener = 3 // TCP_TABLE_OWNER_PID_LISTENER
	var out []listener
	for _, t := range []struct {
		family     uintptr
		size, port int // a row's size, the offsets of its local port and its PID
		pid        int
	}{
		{windows.AF_INET, 24, 8, 20},   // MIB_TCPROW_OWNER_PID
		{windows.AF_INET6, 56, 20, 52}, // MIB_TCP6ROW_OWNER_PID
	} {
		size := uint32(16 << 10)
		for range 3 {
			buf := make([]byte, size)
			r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, t.family, tcpTableOwnerPIDListener, 0)
			if r == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
				continue
			}
			if r != 0 || len(buf) < 4 {
				break
			}
			n := int(binary.LittleEndian.Uint32(buf))
			for i := range n {
				row := 4 + i*t.size
				if row+t.size > len(buf) {
					break
				}
				port := int(binary.BigEndian.Uint16(buf[row+t.port:])) // network order, in the low word
				out = append(out, listener{port: port, pid: int(binary.LittleEndian.Uint32(buf[row+t.pid:]))})
			}
			break
		}
	}
	return out
}
