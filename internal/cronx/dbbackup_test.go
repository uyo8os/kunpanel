package cronx

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kunpanel/internal/dbmgr"
)

func TestDBBackupRetention(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const prefix = "mysql-native_app_"
	files := []string{
		prefix + "20261224_020600.sql.gz",
		prefix + "20261224_030648.443602482.sql.gz",
		prefix + "20261224_040650.623754123.sql.gz",
		prefix + "20261224_050651.330209702.sql.gz",
		prefix + "20261224_060655.694509995.sql.gz",
	}
	other := []string{
		"mysql-native_app_logs_20261224_010000.sql.gz",
		"mysql_app_20261224_010000.sql.gz",
		prefix + "20261224_010000.sql.gz.tmp",
		prefix + "20261324_010000.sql.gz",
		prefix + "manual.sql.gz",
	}
	dir := filepath.Join(os.Getenv("KP_DATA_DIR"), "backups", "db")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Concat(files, other) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("dump"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	j := Job{DBKey: "mysql-native", DBName: "app", Keep: 3}
	if _, err := finishDBBackup(j, filepath.Join(dir, files[4])); err != nil {
		t.Fatal(err)
	}
	for i, name := range slices.Concat(files, other) {
		_, err := os.Stat(filepath.Join(dir, name))
		if i < 2 && !os.IsNotExist(err) || i >= 2 && err != nil {
			t.Errorf("unexpected retention for %s: %v", name, err)
		}
	}
	// 远程未配置时必须报告失败，本地最新备份仍可从数据库页面取回。
	j.Remote = true
	if _, err := finishDBBackup(j, filepath.Join(dir, files[4])); err == nil || !strings.Contains(err.Error(), "远程上传失败") {
		t.Fatalf("missing upload failure: %v", err)
	}
	var found []string
	for _, item := range dbmgr.ListBackups(j.DBKey) {
		if _, ok := dbmgr.BackupTime(prefix, item.File); ok {
			found = append(found, item.File)
		}
	}
	if !slices.Equal(found, []string{files[4], files[3], files[2]}) {
		t.Fatalf("unexpected local backups: %v", found)
	}
}

func TestExpiredDBBackups(t *testing.T) {
	const prefix = "postgresql_sales_"
	const a = prefix + "20261224_101112.sql.gz"
	const b = prefix + "20261224_101112.000000001.sql.gz"
	const c = prefix + "20261224_101112.000000002.sql.gz"
	list := []string{c, a, b, c, "../" + a, prefix + "20261220_100000.12.sql.gz"}
	old, err := expiredDBBackups(list, prefix, c, 2)
	if err != nil || !slices.Equal(old, []string{a}) {
		t.Fatalf("got %v, %v", old, err)
	}
	for _, current := range []string{"missing", a} {
		if old, err := expiredDBBackups(list, prefix, current, 1); err == nil || len(old) != 0 {
			t.Fatalf("unsafe cleanup for %s: %v, %v", current, old, err)
		}
	}
	if old, err := expiredDBBackups(list, prefix, c, 0); err == nil || len(old) != 0 {
		t.Fatalf("invalid retention should not delete anything: %v, %v", old, err)
	}
}
