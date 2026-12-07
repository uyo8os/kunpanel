package server

import (
	"fmt"
	"io"
	"net/http"
	"os"

	"kunpanel/internal/appstore"
	"kunpanel/internal/nativeredis"
)

func redisResponse(w http.ResponseWriter, data any, err error) {
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, data)
}

func (s *Server) redisSettingsAction(w http.ResponseWriter, r *http.Request, action string) {
	switch action {
	case "config":
		text, err := nativeredis.ReadConfig()
		redisResponse(w, map[string]string{"content": text, "path": nativeredis.ConfigPath()}, err)
	case "performance", "persistence":
		fields, err := nativeredis.Settings(action)
		redisResponse(w, fields, err)
	case "config-save", "performance-save", "persistence-save", "keys-enable":
		var req struct {
			Content  string            `json:"content"`
			Settings map[string]string `json:"settings"`
		}
		if readJSON(r, &req) != nil {
			Fail(w, http.StatusBadRequest, "Redis 配置参数无效")
			return
		}
		s.startNativeRedisTask(w, func(log io.Writer) error {
			unlock := lockAppOp(appstore.NativeRedisKey)
			defer unlock()
			if _, ok := appstore.NativeRedisInstance(); !ok {
				return fmt.Errorf("原生 Redis 未安装")
			}
			switch action {
			case "config-save":
				return nativeredis.SaveConfig(req.Content, log)
			case "keys-enable":
				return nativeredis.EnableKeyManager(log)
			case "persistence-save":
				return nativeredis.ApplySettings("persistence", req.Settings, log)
			default:
				return nativeredis.ApplySettings("performance", req.Settings, log)
			}
		})
	case "snapshot-info":
		file, err := nativeredis.OpenSnapshot()
		if os.IsNotExist(err) {
			OK(w, map[string]bool{"available": false})
			return
		}
		if err != nil {
			redisResponse(w, nil, err)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			redisResponse(w, nil, err)
			return
		}
		OK(w, map[string]any{"available": true, "size": info.Size(), "modified_at": info.ModTime()})
	}
}

func (s *Server) nativeRedisSnapshotDownload(w http.ResponseWriter, r *http.Request) {
	if _, ok := appstore.NativeRedisInstance(); !ok {
		Fail(w, http.StatusNotFound, "原生 Redis 未安装")
		return
	}
	f, err := nativeredis.OpenSnapshot()
	if err != nil {
		Fail(w, http.StatusNotFound, "没有可下载的 RDB 快照")
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		Fail(w, http.StatusInternalServerError, "无法读取 RDB 快照")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="redis-dump.rdb"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "redis-dump.rdb", stat.ModTime(), f)
}

func (s *Server) redisKeysAction(w http.ResponseWriter, r *http.Request, action string) {
	ctx := r.Context()
	if action == "databases" {
		data, err := nativeredis.Databases(ctx)
		redisResponse(w, map[string]any{"databases": data, "enabled": nativeredis.KeyManagerEnabled()}, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
	if action == "key-write" {
		var req nativeredis.KeyChange
		if readJSON(r, &req) != nil {
			Fail(w, http.StatusBadRequest, "键参数无效")
			return
		}
		unlock := lockAppOp(appstore.NativeRedisKey)
		defer unlock()
		redisResponse(w, nil, nativeredis.WriteKey(ctx, req))
		return
	}
	var req struct {
		DB           int      `json:"db"`
		ID           string   `json:"id"`
		IDs          []string `json:"ids"`
		Cursor       string   `json:"cursor"`
		Pattern      string   `json:"pattern"`
		TTL          *int64   `json:"ttl_seconds"`
		Confirmation string   `json:"confirmation"`
	}
	if readJSON(r, &req) != nil {
		Fail(w, http.StatusBadRequest, "键操作参数无效")
		return
	}
	switch action {
	case "keys":
		list, err := nativeredis.ScanKeys(ctx, req.DB, req.Cursor, req.Pattern)
		redisResponse(w, list, err)
	case "key":
		key, err := nativeredis.ReadKey(ctx, req.DB, req.ID)
		redisResponse(w, key, err)
	default:
		unlock := lockAppOp(appstore.NativeRedisKey)
		defer unlock()
		switch action {
		case "keys-delete":
			n, err := nativeredis.DeleteKeys(ctx, req.DB, req.IDs)
			redisResponse(w, map[string]int64{"deleted": n}, err)
		case "keys-clear":
			redisResponse(w, nil, nativeredis.ClearDatabase(ctx, req.DB, req.Confirmation))
		case "key-ttl":
			if req.TTL == nil {
				Fail(w, http.StatusBadRequest, "请输入有效期")
				return
			}
			redisResponse(w, nil, nativeredis.SetTTL(ctx, req.DB, req.ID, *req.TTL))
		}
	}
}
