package nativemysql

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type StorageInfo struct {
	Data     string `json:"data"`
	Config   string `json:"config"`
	ErrorLog string `json:"error_log"`
}

func Storage() (StorageInfo, error) {
	path, err := filepath.EvalSymlinks(DataDir())
	if err != nil {
		return StorageInfo{}, err
	}
	return StorageInfo{Data: path, Config: ConfigPath(), ErrorLog: ErrorLogPath()}, nil
}

func cloneSafeConfig(content string, port int) error {
	options, err := validateConfig(content, port)
	if err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, key := range strings.Fields("basedir datadir socket pid_file log_error port bind_address local_infile secure_file_priv mysqlx character_set_server collation_server sql_mode wait_timeout interactive_timeout connect_timeout innodb_flush_log_at_trx_commit skip_name_resolve slow_query_log slow_query_log_file log_output long_query_time max_connect_errors sync_binlog binlog_expire_logs_seconds expire_logs_days query_cache_type") {
		allowed[key] = true
	}
	for _, field := range tuningSettings() {
		allowed[field.Name] = true
	}
	for key := range options {
		if !allowed[key] {
			return fmt.Errorf("配置项 %s 可能引用外部文件，无法自动复制数据目录", key)
		}
	}
	return nil
}

func checkDataTree(path string) error {
	return filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && (!entry.Type().IsRegular() || strings.HasSuffix(entry.Name(), ".isl")) {
			return fmt.Errorf("发现数据目录外部链接或特殊文件：%s", name)
		}
		return nil
	})
}

func pathContains(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func storageDestination(input, source string) (string, error) {
	path := filepath.Clean(strings.TrimSpace(input))
	if !filepath.IsAbs(path) || path == string(filepath.Separator) || strings.ContainsAny(path, "\x00\r\n") {
		return "", fmt.Errorf("请输入新数据目录的绝对路径")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("目标路径的上级目录必须已存在：%w", err)
	}
	if err := checkStorageParent(parent); err != nil {
		return "", err
	}
	path = filepath.Join(parent, filepath.Base(path))
	for _, restricted := range []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/boot", "/proc", "/sys", "/dev", "/run"} {
		if pathContains(restricted, path) {
			return "", fmt.Errorf("目标位于系统目录 %s", restricted)
		}
	}
	if pathContains(source, path) || pathContains(path, source) {
		return "", fmt.Errorf("新目录与现有数据目录不能相同或互相包含")
	}
	if managed, err := filepath.EvalSymlinks(root()); err == nil && pathContains(managed, path) {
		return "", fmt.Errorf("请选择 MySQL 安装目录之外的存储位置")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return "", fmt.Errorf("目标目录必须尚未创建：%s", path)
	}
	return path, nil
}

func copyData(w io.Writer, oldData, newData string) error {
	return run(w, 40*time.Minute, "cp", "-a", "--reflink=auto", "--", oldData+"/.", newData)
}

func MoveStorage(destination string, w io.Writer) error {
	mu.Lock()
	defer mu.Unlock()
	if !Installed() {
		return fmt.Errorf("未安装原生 MySQL")
	}
	conf, err := ReadConfig()
	if err != nil {
		return err
	}
	port, err := Port()
	if err != nil {
		return err
	}
	if err := cloneSafeConfig(conf, port); err != nil {
		return err
	}
	storage, err := Storage()
	if err != nil {
		return err
	}
	destination, err = storageDestination(destination, storage.Data)
	if err != nil {
		return err
	}
	o, err := mysqlOwner(w)
	if err != nil {
		return err
	}
	trial, err := newTrial(o)
	if err != nil {
		return err
	}
	defer os.RemoveAll(trial)
	if err := os.Mkdir(destination, 0o700); err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(destination)
		}
	}()
	running := Status() == "running"
	if running {
		fmt.Fprintln(w, "停止 MySQL，准备复制数据目录")
		if err := service("stop"); err != nil {
			return err
		}
	}
	restore := func(err error) error {
		if running {
			return errors.Join(err, startAndVerify())
		}
		return err
	}
	if err := checkDataTree(storage.Data); err != nil {
		return restore(err)
	}
	if err := testData(Prefix(), trial, storage.Data, w, "", func(socket string) error {
		return checkTablespacePaths(Prefix(), socket)
	}); err != nil {
		return restore(err)
	}
	fmt.Fprintln(w, "复制数据到", destination)
	if err := copyData(w, storage.Data, destination); err != nil {
		return restore(err)
	}
	if err := testData(Prefix(), trial, destination, w, "", nil); err != nil {
		return restore(err)
	}

	backup := filepath.Join(root(), "storage-backup-"+strings.TrimPrefix(filepath.Base(trial), ".mysql-trial-"))
	if err := os.Symlink(destination, backup); err != nil {
		return restore(err)
	}
	if err := exchangePaths(DataDir(), backup); err != nil {
		_ = os.Remove(backup)
		return restore(fmt.Errorf("无法安全切换数据目录：%w", err))
	}
	keep = true
	if running {
		if err := startAndVerify(); err != nil {
			if stopErr := service("stop"); stopErr != nil {
				return errors.Join(err, stopErr)
			}
			if swapErr := exchangePaths(DataDir(), backup); swapErr != nil {
				return errors.Join(err, swapErr)
			}
			keep = false
			_ = os.Remove(backup)
			return restore(fmt.Errorf("新目录启动失败，已切回原目录：%w", err))
		}
	}
	if info, err := os.Lstat(backup); err == nil && info.Mode()&os.ModeSymlink != 0 {
		fmt.Fprintln(w, "原数据保留于", storage.Data)
		_ = os.Remove(backup)
	} else {
		fmt.Fprintln(w, "原数据保留于", backup)
	}
	fmt.Fprintln(w, "当前数据目录", destination)
	return nil
}
