package nativeredis

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func managementACL(token []byte) string {
	return fmt.Sprintf("user %s reset on #%x ~* +info +bgsave +select +scan +type +pttl +dbsize +strlen +getrange +hlen +hscan +llen +lrange +scard +srandmember +zcard +zrange +xlen +xrange +set +expire +persist +unlink +flushdb +watch +multi +exec +hset +rpush +sadd +zadd", panelUser, sha256.Sum256(token))
}

func KeyManagerEnabled() bool {
	token, err := os.ReadFile(tokenPath())
	if err != nil {
		return false
	}
	acl, err := os.ReadFile(aclPath())
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(acl), "\n") {
		if strings.TrimSpace(line) == managementACL(token) {
			return true
		}
	}
	return false
}

func EnableKeyManager(log io.Writer) error {
	if !ownUnit() {
		return fmt.Errorf("原生 Redis 未安装")
	}
	if KeyManagerEnabled() {
		return nil
	}
	token, err := os.ReadFile(tokenPath())
	if err != nil {
		return err
	}
	old, err := os.ReadFile(aclPath())
	if err != nil {
		return err
	}
	worker, err := ensureUser(workerUser, log)
	if err != nil {
		return err
	}
	lines := strings.Split(string(old), "\n")
	found := false
	hash := fmt.Sprintf("#%x", sha256.Sum256(token))
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "user" && fields[1] == panelUser {
			if found || !slices.Contains(fields, hash) {
				return fmt.Errorf("无法确认面板 Redis 账号的 ACL")
			}
			lines[i] = managementACL(token)
			found = true
		}
	}
	if !found {
		return fmt.Errorf("找不到面板 Redis 账号")
	}
	running := Status() == "running"
	if running {
		if err := stopForMaintenance(); err != nil {
			return err
		}
	}
	start := func() error {
		if running {
			return control("start")
		}
		return nil
	}
	if err := writeACL([]byte(strings.Join(lines, "\n")), worker.gid); err != nil {
		return errors.Join(err, writeACL(old, worker.gid), start())
	}
	if err := start(); err != nil {
		if stopErr := stopForMaintenance(); stopErr != nil {
			return errors.Join(err, stopErr)
		}
		if restoreErr := writeACL(old, worker.gid); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return errors.Join(err, start())
	}
	return nil
}

type Database struct {
	Index int   `json:"index"`
	Keys  int64 `json:"keys"`
}

func Databases(ctx context.Context) ([]Database, error) {
	text, err := ReadConfig()
	if err != nil {
		return nil, err
	}
	values, err := parseSettings(text)
	if err != nil {
		return nil, err
	}
	conn, err := panelConnection(ctx, -1)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	reply, err := conn.call("INFO", "keyspace")
	if err != nil {
		return nil, err
	}
	body, _ := reply.(string)
	dbs := make([]Database, databaseCount(values))
	for i := range dbs {
		dbs[i].Index = i
	}
	for _, line := range strings.Split(body, "\n") {
		name, data, ok := strings.Cut(line, ":keys=")
		if !ok || !strings.HasPrefix(name, "db") {
			continue
		}
		index, err := strconv.Atoi(name[2:])
		if err != nil || index < 0 || index >= len(dbs) {
			continue
		}
		value, _, _ := strings.Cut(data, ",")
		dbs[index].Keys, _ = strconv.ParseInt(value, 10, 64)
	}
	return dbs, nil
}

type RedisKey struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Length int64  `json:"length"`
	TTL    int64  `json:"ttl_ms"`
}

type KeyPage struct {
	Keys   []RedisKey `json:"keys"`
	Cursor string     `json:"cursor"`
	Total  int64      `json:"total"`
}

var lengthCommands = map[string]string{"string": "STRLEN", "list": "LLEN", "hash": "HLEN", "set": "SCARD", "zset": "ZCARD", "stream": "XLEN"}

func inspectKey(c *redisConn, key string) (RedisKey, error) {
	info := RedisKey{ID: base64.RawURLEncoding.EncodeToString([]byte(key)), Name: key, Length: -1}
	if key == "" {
		info.ID = "."
	}
	t, err := c.call("TYPE", key)
	if err != nil {
		return info, err
	}
	info.Type, _ = t.(string)
	ttl, err := c.call("PTTL", key)
	if err != nil {
		return info, err
	}
	info.TTL, _ = ttl.(int64)
	if command := lengthCommands[info.Type]; command != "" {
		if size, err := c.call(command, key); err == nil {
			info.Length, _ = size.(int64)
		} else if !strings.Contains(err.Error(), "WRONGTYPE") {
			return info, err
		}
	}
	return info, nil
}

func keyConnection(ctx context.Context, db int) (*redisConn, error) {
	if db < 0 || db >= 1024 {
		return nil, fmt.Errorf("逻辑库编号无效")
	}
	if !KeyManagerEnabled() {
		return nil, fmt.Errorf("请先启用 Redis 键管理")
	}
	return panelConnection(ctx, db)
}

func keyText(id string) (string, error) {
	if id == "." {
		return "", nil
	}
	if id == "" || len(id) > 128<<10 {
		return "", fmt.Errorf("Redis 键标识无效")
	}
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", fmt.Errorf("Redis 键标识无效")
	}
	return string(raw), nil
}

func ScanKeys(ctx context.Context, db int, cursor, pattern string) (KeyPage, error) {
	out := KeyPage{Keys: []RedisKey{}, Cursor: "0"}
	if cursor == "" {
		cursor = "0"
	}
	if _, err := strconv.ParseUint(cursor, 10, 64); err != nil || len(pattern) > 512 {
		return out, fmt.Errorf("搜索参数无效")
	}
	if pattern == "" {
		pattern = "*"
	}
	c, err := keyConnection(ctx, db)
	if err != nil {
		return out, err
	}
	defer c.Close()
	total, err := c.call("DBSIZE")
	if err != nil {
		return out, err
	}
	out.Total, _ = total.(int64)
	for range 8 {
		raw, err := c.call("SCAN", cursor, "MATCH", pattern, "COUNT", "25")
		if err != nil {
			return out, err
		}
		page, ok := raw.([]any)
		if !ok || len(page) != 2 {
			return out, fmt.Errorf("Redis 扫描结果格式无效")
		}
		cursor, _ = page[0].(string)
		if cursor == "" {
			return out, fmt.Errorf("Redis 返回无效的扫描位置")
		}
		names, _ := page[1].([]any)
		if len(names) > 400 {
			return out, fmt.Errorf("本次扫描返回的键过多，请缩小搜索范围")
		}
		out.Cursor = cursor
		for _, name := range names {
			key, ok := name.(string)
			if !ok {
				continue
			}
			info, err := inspectKey(c, key)
			if err != nil {
				return out, err
			}
			if info.Type != "none" && info.TTL != -2 {
				out.Keys = append(out.Keys, info)
			}
		}
		if len(out.Keys) > 0 || cursor == "0" {
			break
		}
	}
	return out, nil
}

type KeyDetail struct {
	RedisKey
	Value    any  `json:"value"`
	Editable bool `json:"editable"`
	Preview  bool `json:"preview"`
}

func ReadKey(ctx context.Context, db int, id string) (KeyDetail, error) {
	key, err := keyText(id)
	if err != nil {
		return KeyDetail{}, err
	}
	c, err := keyConnection(ctx, db)
	if err != nil {
		return KeyDetail{}, err
	}
	defer c.Close()
	meta, err := inspectKey(c, key)
	if err != nil {
		return KeyDetail{}, err
	}
	if meta.Type == "none" || meta.TTL == -2 {
		return KeyDetail{}, fmt.Errorf("键已过期或不存在")
	}
	out := KeyDetail{RedisKey: meta}
	var command []string
	switch meta.Type {
	case "string":
		command = []string{"GETRANGE", key, "0", "65535"}
	case "list":
		command = []string{"LRANGE", key, "0", "15"}
	case "hash":
		command = []string{"HSCAN", key, "0", "COUNT", "10"}
	case "set":
		command = []string{"SRANDMEMBER", key, "16"}
	case "zset":
		command = []string{"ZRANGE", key, "0", "15", "WITHSCORES"}
	case "stream":
		command = []string{"XRANGE", key, "-", "+", "COUNT", "16"}
	default:
		return out, nil
	}
	out.Value, err = c.call(command...)
	if err != nil {
		return KeyDetail{}, err
	}
	if meta.Type == "string" {
		value, _ := out.Value.(string)
		out.Editable = meta.Length <= 65536 && utf8.ValidString(value)
		out.Preview = !out.Editable
	} else {
		out.Preview = true
		if meta.Type == "hash" {
			if parts, ok := out.Value.([]any); ok && len(parts) == 2 {
				out.Value = parts[1]
			}
		}
		if items, ok := out.Value.([]any); ok && len(items) > 32 {
			out.Value = items[:32]
		}
	}
	return out, nil
}

type KeyChange struct {
	DB    int             `json:"db"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
	TTL   *int64          `json:"ttl_seconds"`
}

func createCommand(change KeyChange) ([]string, error) {
	args := []string{}
	switch change.Type {
	case "string":
		var value *string
		if err := json.Unmarshal(change.Value, &value); err != nil || value == nil {
			return nil, fmt.Errorf("字符串键需要文本值")
		}
		return []string{"SET", change.Name, *value}, nil
	case "hash":
		var value map[string]string
		if err := json.Unmarshal(change.Value, &value); err != nil || len(value) == 0 || len(value) > 128 {
			return nil, fmt.Errorf("哈希值应为 1–128 个字段的 JSON 对象")
		}
		args = []string{"HSET", change.Name}
		for field, text := range value {
			args = append(args, field, text)
		}
	case "list", "set":
		var value []string
		if err := json.Unmarshal(change.Value, &value); err != nil || len(value) == 0 || len(value) > 128 {
			return nil, fmt.Errorf("请输入包含 1–128 个字符串的 JSON 数组")
		}
		command := "RPUSH"
		if change.Type == "set" {
			command = "SADD"
		}
		args = append([]string{command, change.Name}, value...)
	case "zset":
		var items []struct {
			Member string   `json:"member"`
			Score  *float64 `json:"score"`
		}
		if err := json.Unmarshal(change.Value, &items); err != nil || len(items) == 0 || len(items) > 128 {
			return nil, fmt.Errorf("请输入有序集合成员和分数的 JSON 数组")
		}
		args = []string{"ZADD", change.Name}
		for _, item := range items {
			if item.Score == nil || math.IsInf(*item.Score, 0) || math.IsNaN(*item.Score) {
				return nil, fmt.Errorf("有序集合成员缺少有效分数")
			}
			args = append(args, strconv.FormatFloat(*item.Score, 'g', -1, 64), item.Member)
		}
	default:
		return nil, fmt.Errorf("不支持创建该键类型")
	}
	return args, nil
}

func validTTL(ttl *int64) bool { return ttl == nil || *ttl >= 0 && *ttl <= 315360000 }

func WriteKey(ctx context.Context, change KeyChange) error {
	if !validTTL(change.TTL) || len(change.Value) > 128<<10 {
		return fmt.Errorf("键值过大或有效期无效")
	}
	key := change.Name
	if change.ID != "" {
		var err error
		key, err = keyText(change.ID)
		if err != nil {
			return err
		}
		change.Name, change.Type = key, "string"
	} else if key == "" || len(key) > 4096 {
		return fmt.Errorf("请输入不超过 4096 字节的键名")
	}
	args, err := createCommand(change)
	if err != nil {
		return err
	}
	c, err := keyConnection(ctx, change.DB)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.call("WATCH", key); err != nil {
		return err
	}
	typeReply, err := c.call("TYPE", key)
	if err != nil {
		return err
	}
	if change.ID == "" && typeReply != "none" {
		return fmt.Errorf("键已存在")
	}
	if change.ID != "" && typeReply != "string" {
		return fmt.Errorf("键已过期或类型已改变")
	}
	if args[0] == "SET" {
		if change.TTL != nil && *change.TTL > 0 {
			args = append(args, "EX", strconv.FormatInt(*change.TTL, 10))
		} else if change.ID != "" && change.TTL == nil {
			args = append(args, "KEEPTTL")
		}
	}
	if _, err := c.call("MULTI"); err != nil {
		return err
	}
	if _, err := c.call(args...); err != nil {
		return err
	}
	if args[0] != "SET" && change.TTL != nil && *change.TTL > 0 {
		if _, err := c.call("EXPIRE", key, strconv.FormatInt(*change.TTL, 10)); err != nil {
			return err
		}
	}
	result, err := c.call("EXEC")
	if err == nil && result == nil {
		return fmt.Errorf("键已被其他客户端修改，请刷新")
	}
	return err
}

func SetTTL(ctx context.Context, db int, id string, ttl int64) error {
	if !validTTL(&ttl) {
		return fmt.Errorf("有效期无效")
	}
	key, err := keyText(id)
	if err != nil {
		return err
	}
	c, err := keyConnection(ctx, db)
	if err != nil {
		return err
	}
	defer c.Close()
	if ttl == 0 {
		_, err = c.call("PERSIST", key)
	} else {
		_, err = c.call("EXPIRE", key, strconv.FormatInt(ttl, 10))
	}
	return err
}

func DeleteKeys(ctx context.Context, db int, ids []string) (int64, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return 0, fmt.Errorf("一次可删除 1–100 个键")
	}
	args := []string{"UNLINK"}
	for _, id := range ids {
		key, err := keyText(id)
		if err != nil {
			return 0, err
		}
		args = append(args, key)
	}
	c, err := keyConnection(ctx, db)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	reply, err := c.call(args...)
	n, _ := reply.(int64)
	return n, err
}

func ClearDatabase(ctx context.Context, db int, confirmation string) error {
	if confirmation != "DB"+strconv.Itoa(db) {
		return fmt.Errorf("请输入要清空的库名确认")
	}
	c, err := keyConnection(ctx, db)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.call("FLUSHDB", "ASYNC")
	return err
}
