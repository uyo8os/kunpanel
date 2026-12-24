package cronx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kunpanel/internal/dbmgr"
	"kunpanel/internal/remotex"
)

// 本地和远程分别按同一份策略轮转。只有列表中包含本次新备份才允许清理。
func expiredDBBackups(names []string, prefix, current string, keep int) ([]string, error) {
	if keep < 1 {
		return nil, fmt.Errorf("保留份数必须大于 0")
	}
	stamps := make(map[string]time.Time)
	var files []string
	for _, name := range names {
		if _, seen := stamps[name]; seen {
			continue
		}
		if stamp, ok := dbmgr.BackupTime(prefix, name); ok {
			stamps[name] = stamp
			files = append(files, name)
		}
	}
	if _, found := stamps[current]; !found {
		return nil, fmt.Errorf("未在列表中找到本次备份 %s，已跳过清理", current)
	}
	if len(files) <= keep {
		return nil, nil
	}
	sort.Slice(files, func(i, j int) bool {
		a, b := files[i], files[j]
		if stamps[a].Equal(stamps[b]) {
			return a < b
		}
		return stamps[a].Before(stamps[b])
	})
	expired := files[:len(files)-keep]
	for _, name := range expired {
		if name == current {
			return nil, fmt.Errorf("本次备份时间早于已有备份，请检查服务器时间，已跳过清理")
		}
	}
	return expired, nil
}

func pruneLocalDBBackups(dir string, expired remotex.ExpiredFiles) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	old, err := expired(names)
	if err != nil {
		return err
	}
	for _, name := range old {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func finishDBBackup(j Job, file string) (string, error) {
	prefix := dbmgr.BackupPrefix(j.DBKey, j.DBName)
	expired := func(names []string) ([]string, error) {
		return expiredDBBackups(names, prefix, filepath.Base(file), j.Keep)
	}
	messages := []string{"本地备份完成: " + file}
	var failures []error
	if j.Remote {
		remote, err := remotex.UploadWithRetention(remotex.LoadPlain(), file, expired)
		if remote != "" {
			messages = append(messages, "远程上传完成: "+remote)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	if err := pruneLocalDBBackups(filepath.Dir(file), expired); err != nil {
		failures = append(failures, fmt.Errorf("本地备份清理失败: %w", err))
	}
	if err := errors.Join(failures...); err != nil {
		messages = append(messages, err.Error())
		return strings.Join(messages, "\n"), err
	}
	messages = append(messages, fmt.Sprintf("每个备份位置保留最近 %d 份", j.Keep))
	return strings.Join(messages, "\n"), nil
}
