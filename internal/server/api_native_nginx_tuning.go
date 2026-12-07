package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/util"
	"kunpanel/internal/websites"
)

func (s *Server) nativeNginxLoad(w http.ResponseWriter, r *http.Request) {
	if !nativenginx.Installed() {
		Fail(w, http.StatusBadRequest, "未安装原生 Nginx")
		return
	}
	stats, err := nativenginx.ReadLoad(r.Context())
	if err == nil {
		OK(w, map[string]any{"enabled": true, "stats": stats})
		return
	}
	if nativenginx.Status() != "running" {
		OK(w, map[string]any{"error": "请先启动原生 Nginx"})
		return
	}
	main, err := os.ReadFile(nativenginx.ConfigPath())
	if err != nil {
		Fail(w, http.StatusInternalServerError, "读取 nginx.conf 失败: "+err.Error())
		return
	}
	enabled := nativenginx.HasStatusServer(string(main))
	OK(w, map[string]any{"enabled": enabled, "can_enable": !enabled, "error": "暂未读取到 Nginx 统计数据"})
}

func enableNativeNginxLoad() error {
	path := nativenginx.ConfigPath()
	main, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	candidate, err := nativenginx.WithStatusServer(string(main))
	if err != nil {
		return err
	}
	if err := nativenginx.PrepareStatusSocket(); err != nil {
		return err
	}
	_, err = saveNativeNginxConfig(path, candidate, nativeNginxConfigOps())
	return err
}

func readNativeTuningFiles() (main, gzip string, err error) {
	data, err := os.ReadFile(nativenginx.ConfigPath())
	if err != nil {
		return "", "", err
	}
	fragment, err := os.ReadFile(websites.GzipConfigPath())
	if err != nil && !os.IsNotExist(err) {
		return "", "", err
	}
	return string(data), string(fragment), nil
}

func nativeNginxPerformance() ([]nativenginx.PerformanceField, error) {
	main, gzip, err := readNativeTuningFiles()
	if err != nil {
		return nil, err
	}
	return nativenginx.Performance(main, gzip)
}

func nativeNginxGzip() (string, error) {
	fields, err := nativeNginxPerformance()
	if err != nil {
		return "", err
	}
	for _, field := range fields {
		if field.Name == "gzip" {
			return field.Value, nil
		}
	}
	return "", nil
}

func updateNativeNginxPerformance(values map[string]string) (string, error) {
	main, gzip, err := readNativeTuningFiles()
	if err != nil {
		return "", err
	}
	newMain, newGzip, err := nativenginx.TunePerformance(main, gzip, values)
	if err != nil {
		return "", err
	}
	if main == newMain && gzip == newGzip {
		return "参数未更改", nil
	}
	ops := nativeNginxConfigOps()
	if gzip != newGzip {
		path := websites.GzipConfigPath()
		fi, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("Gzip 配置片段不是普通文件")
		}
		staged, err := os.CreateTemp(filepath.Dir(path), ".gzip-tuning-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(staged.Name())
		_, err = staged.WriteString(newGzip)
		closeErr := staged.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
		candidate, err := nativenginx.WithCandidateInclude(newMain, path, staged.Name())
		if err != nil {
			return "", err
		}
		ops.test = func(testPath string) (string, error) {
			if err := os.WriteFile(testPath, []byte(candidate), 0o600); err != nil {
				return "", err
			}
			return nativeNginxTest(testPath)
		}
		ops.applyInclude = func() error { return util.AtomicWriteString(path, newGzip, fi.Mode().Perm()) }
		ops.restoreInclude = func() error { return util.AtomicWriteString(path, gzip, fi.Mode().Perm()) }
	}
	return saveNativeNginxConfig(nativenginx.ConfigPath(), newMain, ops)
}
