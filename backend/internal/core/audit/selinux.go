package audit

import (
	"regexp"
	"strconv"
	"strings"
)

// SELinuxAVC represents one parsed Linux kernel / auditd SELinux AVC denial line.
type SELinuxAVC struct {
	PID         int      `json:"pid,omitempty"`
	Comm        string   `json:"comm,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Path        string   `json:"path,omitempty"`
	Name        string   `json:"name,omitempty"`
	SContext    string   `json:"scontext,omitempty"`
	TContext    string   `json:"tcontext,omitempty"`
	TClass      string   `json:"tclass,omitempty"`
	Permissive  bool     `json:"permissive,omitempty"`
	RawLine     string   `json:"raw_line"`
}

var (
	avcPermRe = regexp.MustCompile(`avc:\s+denied\s+\{\s*([^}]+)\s*\}`)
	avcKVRe   = regexp.MustCompile(`(\b[a-zA-Z0-9_]+)=("([^"]*)"|([^\s]+))`)
)

// ParseSELinuxAVC parses a standard Linux SELinux AVC denial line from /var/log/audit/audit.log or dmesg.
func ParseSELinuxAVC(line string) (SELinuxAVC, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.Contains(trimmed, "avc:") || !strings.Contains(trimmed, "denied") {
		return SELinuxAVC{}, false
	}

	out := SELinuxAVC{RawLine: trimmed}
	if m := avcPermRe.FindStringSubmatch(trimmed); len(m) == 2 {
		out.Permissions = strings.Fields(m[1])
	}
	for _, m := range avcKVRe.FindAllStringSubmatch(trimmed, -1) {
		key := m[1]
		val := m[3]
		if val == "" {
			val = m[4]
		}
		switch key {
		case "pid":
			if n, err := strconv.Atoi(val); err == nil {
				out.PID = n
			}
		case "comm":
			out.Comm = val
		case "path":
			out.Path = val
		case "name":
			out.Name = val
		case "scontext":
			out.SContext = val
		case "tcontext":
			out.TContext = val
		case "tclass":
			out.TClass = val
		case "permissive":
			out.Permissive = val == "1"
		}
	}
	if len(out.Permissions) == 0 && out.SContext == "" && out.TContext == "" {
		return SELinuxAVC{}, false
	}
	return out, true
}
