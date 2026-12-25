package config

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// PortRange is one entry of reserved_ports: a port, or a range of them, as
// 8080, "8080" or "8090-8092".
type PortRange struct{ Lo, Hi int }

// Ports are the ports reserved_ports lists.
type Ports []PortRange

// Has reports whether port is one of them.
func (ps Ports) Has(port int) bool {
	for _, r := range ps {
		if port >= r.Lo && port <= r.Hi {
			return true
		}
	}
	return false
}

func (r PortRange) String() string {
	if r.Lo == r.Hi {
		return strconv.Itoa(r.Lo)
	}
	return fmt.Sprintf("%d-%d", r.Lo, r.Hi)
}

// MarshalJSON writes a port as a number and a range as "8090-8092".
func (r PortRange) MarshalJSON() ([]byte, error) {
	if r.Lo == r.Hi {
		return json.Marshal(r.Lo)
	}
	return json.Marshal(r.String())
}

// UnmarshalJSON reads a port as a number or text, or a range "8090-8092".
// Anything else is an error: a port the user meant to keep off is never
// left open by a typo.
func (r *PortRange) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	text := strings.TrimSpace(fmt.Sprint(v))
	if f, ok := v.(float64); ok {
		text = strconv.FormatFloat(f, 'f', -1, 64)
	}
	lo, hi, isRange := strings.Cut(text, "-")
	if !isRange {
		hi = lo
	}
	a, err1 := strconv.Atoi(strings.TrimSpace(lo))
	z, err2 := strconv.Atoi(strings.TrimSpace(hi))
	if err1 != nil || err2 != nil || a < 1 || z > 65535 || a > z {
		return fmt.Errorf("reserved_ports: %s is not a port or a range such as \"8090-8092\"", b)
	}
	*r = PortRange{a, z}
	return nil
}
