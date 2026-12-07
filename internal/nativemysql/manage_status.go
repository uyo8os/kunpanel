package nativemysql

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type PerformanceSetting struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Value   string `json:"value"`
	Running string `json:"running,omitempty"`
}

var settings = []PerformanceSetting{
	{Name: "max_connections", Label: "最大连接数", Kind: "number"},
	{Name: "table_open_cache", Label: "打开表缓存", Kind: "number"},
	{Name: "thread_cache_size", Label: "线程缓存", Kind: "number"},
	{Name: "innodb_buffer_pool_size", Label: "InnoDB 缓冲池", Kind: "size"},
	{Name: "key_buffer_size", Label: "MyISAM 键缓存", Kind: "size"},
	{Name: "tmp_table_size", Label: "内存临时表上限", Kind: "size"},
	{Name: "max_heap_table_size", Label: "MEMORY 表上限", Kind: "size"},
	{Name: "sort_buffer_size", Label: "每连接排序缓冲区", Kind: "size"},
	{Name: "join_buffer_size", Label: "每连接 JOIN 缓冲区", Kind: "size"},
	{Name: "read_buffer_size", Label: "每连接顺序读缓冲区", Kind: "size"},
	{Name: "read_rnd_buffer_size", Label: "每连接随机读缓冲区", Kind: "size"},
	{Name: "max_allowed_packet", Label: "最大数据包", Kind: "size"},
}

func tuningSettings() []PerformanceSetting {
	out := slices.Clone(settings)
	if Branch(Version()) == "5.7" {
		out = append(out, PerformanceSetting{Name: "query_cache_size", Label: "查询缓存", Kind: "size"})
	}
	return out
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func mysqlRows(ctx context.Context, query string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd, err := Command(ctx, "mysql", "--batch", "--raw", "--skip-column-names", "--execute="+query)
	if err != nil {
		return nil, err
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("无法读取 MySQL 数据：%s (%w)", strings.TrimSpace(string(out)), err)
	}
	values := make(map[string]string)
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, "\t"); ok {
			values[strings.ToLower(k)] = strings.TrimSuffix(v, "\r")
		}
	}
	return values, nil
}

var statusNames = []string{
	"Uptime", "Connections", "Bytes_sent", "Bytes_received", "Questions", "Com_commit", "Com_rollback",
	"Threads_connected", "Threads_running", "Max_used_connections", "Threads_created", "Key_reads", "Key_read_requests",
	"Innodb_buffer_pool_reads", "Innodb_buffer_pool_read_requests", "Created_tmp_disk_tables", "Created_tmp_tables",
	"Open_tables", "Select_scan", "Select_full_join", "Sort_merge_passes", "Qcache_hits", "Com_select", "Aborted_connects",
}

type ServerStatus struct {
	Counters       map[string]uint64 `json:"counters"`
	SampledAt      int64             `json:"sampled_at"`
	BinlogFile     string            `json:"binlog_file,omitempty"`
	BinlogPosition string            `json:"binlog_position,omitempty"`
}

func RuntimeStatus(ctx context.Context) (ServerStatus, error) {
	query := "SHOW GLOBAL STATUS WHERE Variable_name IN ('" + strings.Join(statusNames, "','") + "')"
	status, err := mysqlRows(ctx, query)
	if err != nil {
		return ServerStatus{}, err
	}
	out := ServerStatus{Counters: make(map[string]uint64), SampledAt: time.Now().UnixMilli()}
	for k, v := range status {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			out.Counters[k] = n
		}
	}
	statement := "SHOW BINARY LOG STATUS"
	if branch := Branch(Version()); branch == "5.7" || branch == "8.0" {
		statement = "SHOW MASTER STATUS"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if cmd, err := Command(ctx, "mysql", "--batch", "--skip-column-names", "--execute="+statement); err == nil {
		if raw, err := cmd.Output(); err == nil {
			if fields := strings.Split(strings.TrimSpace(string(raw)), "\t"); len(fields) >= 2 {
				out.BinlogFile, out.BinlogPosition = fields[0], fields[1]
			}
		}
	}
	return out, nil
}

func Performance(ctx context.Context) ([]PerformanceSetting, error) {
	conf, err := ReadConfig()
	if err != nil {
		return nil, err
	}
	options, err := parseConfig(conf)
	if err != nil {
		return nil, err
	}
	out := tuningSettings()
	if Status() == "running" {
		names := make([]string, 0, len(out))
		for _, field := range out {
			names = append(names, field.Name)
		}
		current, err := mysqlRows(ctx, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('"+strings.Join(names, "','")+"')")
		if err != nil {
			return nil, err
		}
		for i := range out {
			out[i].Running = current[out[i].Name]
		}
	}
	for i := range out {
		out[i].Value = options[out[i].Name].value
	}
	return out, nil
}

func tuneValue(input, kind string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(input))
	if value == "" {
		return "", nil
	}
	number, multiplier := value, uint64(1)
	if kind == "size" && len(value) > 1 {
		switch value[len(value)-1] {
		case 'K':
			multiplier = 1 << 10
		case 'M':
			multiplier = 1 << 20
		case 'G':
			multiplier = 1 << 30
		}
		if multiplier != 1 {
			number = value[:len(value)-1]
		}
	}
	n, err := strconv.ParseUint(number, 10, 64)
	if err != nil || n > (1<<63-1)/multiplier {
		return "", fmt.Errorf("请输入有效整数或带 K、M、G 单位的大小")
	}
	return value, nil
}

func Tune(values map[string]string) error {
	mu.Lock()
	defer mu.Unlock()
	if !Installed() {
		return fmt.Errorf("未安装原生 MySQL")
	}
	old, mode, err := loadConfig()
	if err != nil {
		return err
	}
	options, err := parseConfig(old)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(options["port"].value)
	if err != nil {
		return err
	}
	allowed := tuningSettings()
	for key, value := range values {
		index := slices.IndexFunc(allowed, func(field PerformanceSetting) bool { return field.Name == key })
		if index < 0 {
			return fmt.Errorf("不支持的性能参数 %s", key)
		}
		value, err := tuneValue(value, allowed[index].Kind)
		if err != nil {
			return fmt.Errorf("%s：%w", key, err)
		}
		values[key] = value
	}
	return saveConfigLocked(old, editConfig(old, options, values), mode, port)
}

func mysqldOutput(worker owner, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(Prefix(), "bin", "mysqld"), args...)
	cmd.Env = libraryEnv(Prefix())
	if err := asMySQLWorker(cmd, worker); err != nil {
		return "", err
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return string(out), err
}
