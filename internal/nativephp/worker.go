package nativephp

import (
	"fmt"
	"os"
	"strings"

	"kunpanel/internal/util"
)

const SharedWorkerUser = "kunpanel-www"
const workerComment = "KunPanel PHP websites"
const legacyWorkerUser = "nobody"

func EnsureWorkerAccount() error {
	if !systemd() || os.Geteuid() != 0 {
		return nil
	}
	return util.EnsureSystemAccount(SharedWorkerUser, workerComment)
}

// WorkerUser reads the [www] pool of the bound version. Older installations
// use nobody; a version update must keep that account and its file access.
func WorkerUser(minor string) (string, error) {
	content, err := os.ReadFile(ConfigPath(minor))
	if os.IsNotExist(err) {
		return legacyWorkerUser, nil
	}
	if err != nil {
		return "", err
	}
	pool := ""
	username := ""
	for line := range strings.SplitSeq(string(content), "\n") {
		line, _, _ = strings.Cut(line, ";")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			pool = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if pool == "www" && ok && strings.TrimSpace(key) == "user" {
			username = strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	if username == "" {
		return "", fmt.Errorf("未在 PHP %s 的 [www] 池中找到运行用户", minor)
	}
	return username, nil
}
