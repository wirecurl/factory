package hostapi

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// readSystem fills in memory, disk and load from /proc and the file system
// that holds dir. Missing values stay zero.
func readSystem(in *Info, dir string) {
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			kb, _ := strconv.ParseUint(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				in.MemTotal = kb * 1024
			case "MemAvailable:":
				in.MemFree = kb * 1024
			}
		}
		f.Close()
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if fields := strings.Fields(string(b)); len(fields) > 0 {
			in.Load1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err == nil {
		in.DiskFree = st.Bavail * uint64(st.Bsize)
		in.DiskTotal = st.Blocks * uint64(st.Bsize)
	}
}
