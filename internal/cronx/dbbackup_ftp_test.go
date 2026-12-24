package cronx

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kunpanel/internal/remotex"
)

// 用本机 curl 与仅监听回环地址的 FTP 测试服务验证实际的上传、列目录和删除命令。
func TestDBBackupFTP(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl unavailable")
	}
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const prefix = "mysql-native_app_"
	const other = "mysql-native_app_logs_20261220_010000.sql.gz"
	current := prefix + "20261224_150652.664376432.sql.gz"
	local := t.TempDir()
	file := filepath.Join(local, current)
	if err := os.WriteFile(file, []byte("dump"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, deny := range []string{"", "DELE", "STOR", "skipDelete"} {
		t.Run("deny_"+deny, func(t *testing.T) {
			files := map[string]string{other: "other"}
			for i := 1; i <= 5; i++ {
				name := fmt.Sprintf("%s20261224_%02d0600.sql.gz", prefix, i)
				files[name] = "old"
				if err := os.WriteFile(filepath.Join(local, name), []byte("old"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			if err := remotex.Save(remotex.Config{Protocol: "ftp", Host: "127.0.0.1",
				Port: ln.Addr().(*net.TCPAddr).Port, Dir: "daily", User: "test", Password: "test"}); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					conn, err := ln.Accept()
					if err != nil {
						return
					}
					serveBackupFTP(conn, files, deny)
				}
			}()
			log, err := finishDBBackup(Job{DBKey: "mysql-native", DBName: "app", Keep: 3, Remote: true}, file)
			ln.Close()
			<-done
			if (deny == "") != (err == nil) {
				t.Fatalf("unexpected result: %v, %s", err, log)
			}
			if entries, err := os.ReadDir(local); err != nil || len(entries) != 3 {
				t.Fatalf("local retention: %v %v", entries, err)
			}
			if _, err := os.Stat(file); err != nil || files[other] != "other" {
				t.Fatal("lost local backup or unrelated remote file")
			}
			if deny == "" && (len(files) != 4 || files[prefix+"20261224_040600.sql.gz"] != "old" || files[prefix+"20261224_050600.sql.gz"] != "old") ||
				deny == "DELE" && (len(files) != 7 || !strings.Contains(log, "清理失败")) ||
				deny == "skipDelete" && (len(files) != 7 || !strings.Contains(log, "仍存在")) ||
				deny == "STOR" && (len(files) != 6 || !strings.Contains(log, "上传失败")) ||
				deny != "STOR" && files[current] != "dump" {
				t.Fatalf("remote retention: %v, %s", files, log)
			}
		})
	}
}

func serveBackupFTP(conn net.Conn, files map[string]string, deny string) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	reply := func(s string) { fmt.Fprint(conn, s+"\r\n") }
	reply("220 ready")
	var data net.Listener
	var pending string
	inDir := false
	scan := bufio.NewScanner(conn)
	for scan.Scan() {
		cmd, arg, _ := strings.Cut(scan.Text(), " ")
		if cmd == deny {
			reply("550 denied")
			continue
		}
		switch cmd {
		case "USER":
			reply("331 password")
		case "PASS":
			reply("230 ok")
		case "PWD":
			reply("257 \"/\"")
		case "CWD":
			inDir = arg == "daily"
			reply("250 ok")
		case "EPSV":
			var err error
			data, err = net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				return
			}
			defer data.Close()
			data.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
			reply(fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)", data.Addr().(*net.TCPAddr).Port))
		case "STOR", "NLST":
			if !inDir || data == nil {
				reply("550 directory")
				continue
			}
			reply("150 data")
			stream, err := data.Accept()
			if err != nil {
				return
			}
			stream.SetDeadline(time.Now().Add(5 * time.Second))
			if cmd == "STOR" {
				content, _ := io.ReadAll(stream)
				files[arg] = string(content)
			} else {
				for name := range files {
					fmt.Fprint(stream, name+"\r\n")
				}
			}
			stream.Close()
			reply("226 done")
		case "RNFR":
			pending = arg
			reply("350 ok")
		case "RNTO":
			files[arg] = files[pending]
			delete(files, pending)
			reply("250 ok")
		case "DELE":
			if !inDir {
				reply("550 directory")
				continue
			}
			if deny != "skipDelete" {
				delete(files, arg)
			}
			reply("250 ok")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("200 ok")
		}
	}
}
