package sandboxd

import (
	"bufio"
	"os"
	"strings"
)

const defaultAuditLogPath = "/var/log/audit/audit.log"

// ReadRecentAVCDenials tails SELinux AVC denial lines from logPath (default /var/log/audit/audit.log).
// Under minimal-privilege non-root sandboxes where /var/log/audit is absent or host-only,
// it returns an empty slice cleanly without failing health or tool execution.
func ReadRecentAVCDenials(logPath string, maxLines int) []string {
	if strings.TrimSpace(logPath) == "" {
		logPath = defaultAuditLogPath
	}
	if maxLines <= 0 {
		maxLines = 50
	}
	f, err := os.Open(logPath)
	if err != nil {
		return []string{}
	}
	defer f.Close()

	ring := make([]string, 0, maxLines)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, "avc:") && strings.Contains(line, "denied") {
			if len(ring) >= maxLines {
				ring = append(ring[1:], line)
			} else {
				ring = append(ring, line)
			}
		}
	}
	return ring
}
