package hostapi

import (
	"bufio"
	"net/http"
	"os"
	"strconv"
	"strings"

	"factory/internal/host"
)

// Memory is a host's memory for sandboxes: what the machine has, what
// sandboxes may use together, and what each awake one uses. The central
// server places new sandboxes by it.
type Memory struct {
	Total     int64 `json:"total"`
	Available int64 `json:"available"` // MemAvailable: free and reclaimable
	// Budget is what sandboxes may use together: the total less a reserve
	// for the system, Docker and Factory itself.
	Budget    int64                `json:"budget"`
	Sandboxes []host.SandboxMemory `json:"sandboxes"`
}

// DefaultReserve is what a machine keeps for itself unless told
// otherwise: an eighth of its memory, at least 768 MB.
func DefaultReserve(total int64) int64 {
	return max(768<<20, total/8)
}

// memory reports the machine's memory and its awake sandboxes.
func (h *Host) memory() Memory {
	m := Memory{Sandboxes: h.Manager.Memory()}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			kb, _ := strconv.ParseInt(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				m.Total = kb << 10
			case "MemAvailable:":
				m.Available = kb << 10
			}
		}
		f.Close()
	}
	reserve := h.MemoryReserve
	if reserve <= 0 {
		reserve = DefaultReserve(m.Total)
	}
	m.Budget = max(0, m.Total-reserve)
	return m
}

func (h *Host) getMemory(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, h.memory())
}

// ParseBytes reads a size such as 768m, 1.5g or 2G; a plain number is
// bytes.
func ParseBytes(s string) (int64, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimSuffix(s, "b")
	mult := int64(1)
	if n := len(s); n > 0 {
		switch s[n-1] {
		case 'k':
			mult, s = 1<<10, s[:n-1]
		case 'm':
			mult, s = 1<<20, s[:n-1]
		case 'g':
			mult, s = 1<<30, s[:n-1]
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 {
		return 0, &strconv.NumError{Func: "ParseBytes", Num: s, Err: strconv.ErrSyntax}
	}
	return int64(v * float64(mult)), nil
}
