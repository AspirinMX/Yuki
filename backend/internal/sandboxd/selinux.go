package sandboxd

import (
	"bufio"
	"io"
	"os"
	"strings"
)

const defaultAuditLogPath = "/var/log/audit/audit.log"
const maxAuditLogTailBytes = 1024 * 1024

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

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return []string{}
	}
	start := max(info.Size()-maxAuditLogTailBytes, 0)
	reader := bufio.NewReader(io.NewSectionReader(f, start, info.Size()-start))
	if start > 0 {
		// The start of the tail may be in the middle of an audit record.
		if _, err := reader.ReadString('\n'); err != nil {
			return []string{}
		}
	}
	ring := make([]string, 0, maxLines)
	sc := bufio.NewScanner(reader)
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
