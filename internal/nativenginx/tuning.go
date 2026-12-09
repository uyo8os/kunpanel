package nativenginx

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type PerformanceField struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Help        string `json:"help"`
	Value       string `json:"value"`
	Placeholder string `json:"placeholder,omitempty"`
}

type tuningDirective struct {
	PerformanceField
	scope   string
	pattern *regexp.Regexp
}

var (
	positiveNumber = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)
	nginxSize      = regexp.MustCompile(`^[0-9]{1,10}[kKmM]?$`)
	keepaliveTime  = regexp.MustCompile(`^(?:[0-9]{1,9}[yMwdhms]?){1,7}(?: (?:[0-9]{1,9}[yMwdhms]?){1,7})?$`)
	tunable        = []tuningDirective{
		{PerformanceField{"worker_processes", "工作进程", "进程数或 auto", "", "1"}, "", regexp.MustCompile(`^(auto|[1-9][0-9]{0,5})$`)},
		{PerformanceField{"worker_connections", "每进程连接数", "包含客户端和上游连接，受文件描述符上限约束", "", "512"}, "events", positiveNumber},
		{PerformanceField{"keepalive_timeout", "长连接超时", "默认单位秒，例如 65 或 1m。可加第二个值设置响应头中的超时", "", "75s"}, "http", keepaliveTime},
		{PerformanceField{"gzip", "Gzip 压缩", "", "", "off"}, "http", regexp.MustCompile(`^(on|off)$`)},
		{PerformanceField{"gzip_min_length", "最小压缩长度", "默认单位字节，也可填写 1k", "", "20"}, "http", nginxSize},
		{PerformanceField{"gzip_comp_level", "压缩级别", "1–9，级别越高越耗 CPU", "", "1"}, "http", regexp.MustCompile(`^[1-9]$`)},
		{PerformanceField{"client_max_body_size", "最大请求体", "例如 50m。设为 0 时不限制", "", "1m"}, "http", nginxSize},
		{PerformanceField{"server_names_hash_bucket_size", "域名哈希桶大小", "默认取决于 CPU 缓存行大小", "", "自动"}, "http", positiveNumber},
		{PerformanceField{"client_header_buffer_size", "请求头缓冲区", "例如 4k", "", "1k"}, "http", nginxSize},
		{PerformanceField{"client_body_buffer_size", "请求体缓冲区", "例如 16k。默认取决于系统页大小", "", "8k / 16k"}, "http", nginxSize},
	}
)

type configDirective struct {
	scope, name string
	start, end  int
	headerStart int
	parent      int
	block       bool
	spans       [][2]int
}

// configDirectives records source ranges so editing a parameter leaves comments,
// quoted strings and unrelated blocks in place.
func configDirectives(conf string, rootScope string) ([]configDirective, error) {
	scopes := []string{rootScope}
	parents := []int{-1}
	var words [][2]int
	var directives []configDirective
	for i := 0; i < len(conf); {
		switch conf[i] {
		case ' ', '\t', '\r', '\n':
			i++
		case '#':
			for i < len(conf) && conf[i] != '\n' {
				i++
			}
		case ';', '{', '}':
			scope := strings.Join(scopes, "/")
			scope = strings.TrimPrefix(scope, "/")
			switch conf[i] {
			case ';', '{':
				if len(words) == 0 {
					return nil, fmt.Errorf("无法识别 Nginx 指令")
				}
				name := conf[words[0][0]:words[0][1]]
				parent := parents[len(parents)-1]
				if conf[i] == '{' {
					parents = append(parents, len(directives))
					directives = append(directives, configDirective{scope: scope, name: name, start: i, end: i, headerStart: words[0][0], parent: parent, block: true, spans: words[1:]})
					scopes = append(scopes, name)
				} else {
					directives = append(directives, configDirective{scope: scope, name: name, start: words[0][0], end: i, parent: parent, spans: words[1:]})
				}
			case '}':
				if len(scopes) == 1 || len(words) != 0 {
					return nil, fmt.Errorf("无法识别 Nginx 配置块")
				}
				directives[parents[len(parents)-1]].end = i
				scopes = scopes[:len(scopes)-1]
				parents = parents[:len(parents)-1]
			}
			words = nil
			i++
		default:
			start := i
			var quote byte
			for i < len(conf) {
				c := conf[i]
				switch {
				case c == '\\' && i+1 < len(conf):
					i += 2
					continue
				case quote != 0:
					if c == quote {
						quote = 0
					}
				case c == '\'' || c == '"':
					quote = c
				case c == '$' && i+1 < len(conf) && conf[i+1] == '{':
					end := strings.IndexByte(conf[i+2:], '}')
					if end < 0 {
						return nil, fmt.Errorf("Nginx 配置变量未闭合")
					}
					i += end + 3
					continue
				case strings.ContainsRune(" \t\r\n;{}", rune(c)):
					goto wordDone
				}
				i++
			}
		wordDone:
			if quote != 0 {
				return nil, fmt.Errorf("Nginx 配置引号未闭合")
			}
			words = append(words, [2]int{start, i})
		}
	}
	if len(scopes) != 1 || len(words) != 0 {
		return nil, fmt.Errorf("Nginx 配置未闭合")
	}
	return directives, nil
}

func directiveValue(conf string, d configDirective) string {
	args := make([]string, 0, len(d.spans))
	for _, span := range d.spans {
		raw := conf[span[0]:span[1]]
		if len(raw) >= 2 && (raw[0] == '\'' || raw[0] == '"') && raw[0] == raw[len(raw)-1] {
			raw = raw[1 : len(raw)-1]
		}
		args = append(args, raw)
	}
	return strings.Join(args, " ")
}

func gzipDirective(name string) bool {
	return name == "gzip" || name == "gzip_min_length" || name == "gzip_comp_level"
}

// Performance reads the explicit global settings. An empty value means Nginx
// supplies the default or obtains a value from an include.
func Performance(main, gzip string) ([]PerformanceField, error) {
	directives, err := configDirectives(main, "")
	if err != nil {
		return nil, err
	}
	var legacy []configDirective
	if gzip != "" {
		legacy, err = configDirectives(gzip, "http")
		if err != nil {
			return nil, err
		}
	}
	fields := make([]PerformanceField, 0, len(tunable))
	for _, option := range tunable {
		field := option.PerformanceField
		source, scopeDirectives := main, directives
		if gzip != "" && gzipDirective(field.Name) {
			source, scopeDirectives = gzip, legacy
		}
		for _, d := range scopeDirectives {
			if !d.block && d.scope == option.scope && d.name == option.Name && len(d.spans) > 0 {
				field.Value = directiveValue(source, d)
				break
			}
		}
		fields = append(fields, field)
	}
	return fields, nil
}

type configEdit struct {
	start, end int
	text       string
}

func editConfig(conf string, edits []configEdit) string {
	slices.SortStableFunc(edits, func(a, b configEdit) int { return b.start - a.start })
	for _, edit := range edits {
		conf = conf[:edit.start] + edit.text + conf[edit.end:]
	}
	return conf
}

func tuneConfig(conf, rootScope string, values map[string]string) (string, error) {
	directives, err := configDirectives(conf, rootScope)
	if err != nil {
		return "", err
	}
	var edits []configEdit
	insertions := make(map[string][]string)
	for _, option := range tunable {
		value, ok := values[option.Name]
		if !ok {
			continue
		}
		var found *configDirective
		for i := range directives {
			if d := &directives[i]; !d.block && d.scope == option.scope && d.name == option.Name && len(d.spans) > 0 {
				if found != nil {
					return "", fmt.Errorf("配置存在重复指令 %s", option.Name)
				}
				found = d
			}
		}
		if found == nil {
			if value != "" {
				insertions[option.scope] = append(insertions[option.scope], option.Name+" "+value+";")
			}
			continue
		}
		if value == "" {
			edits = append(edits, configEdit{found.start, found.end + 1, ""})
			continue
		}
		if directiveValue(conf, *found) == value {
			continue
		}
		parts := strings.Fields(value)
		for i, span := range found.spans {
			var part string
			if i < len(parts) {
				part = parts[i]
			}
			if i == len(found.spans)-1 && i+1 < len(parts) {
				part = strings.Join(parts[i:], " ")
			}
			edits = append(edits, configEdit{span[0], span[1], part})
		}
	}
	for _, scope := range []string{"", "events", "http"} {
		lines := insertions[scope]
		if len(lines) == 0 {
			continue
		}
		if scope == rootScope {
			edits = append(edits, configEdit{len(conf), len(conf), "\n" + strings.Join(lines, "\n") + "\n"})
			continue
		}
		found := false
		for _, d := range directives {
			if d.block && d.scope == rootScope && d.name == scope {
				edits = append(edits, configEdit{d.start + 1, d.start + 1, "\n    " + strings.Join(lines, "\n    ") + "\n"})
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("主配置缺少 %s 块", scope)
		}
	}
	return editConfig(conf, edits), nil
}

// TunePerformance applies the submitted fields only. Legacy panel Gzip
// directives stay in their own fragment if that fragment supplies them.
func TunePerformance(main, gzip string, changes map[string]string) (string, string, error) {
	mainValues, gzipValues := make(map[string]string), make(map[string]string)
	for key, value := range changes {
		idx := slices.IndexFunc(tunable, func(field tuningDirective) bool { return field.Name == key })
		if idx < 0 {
			return "", "", fmt.Errorf("不支持的性能参数 %s", key)
		}
		value = strings.TrimSpace(value)
		if value != "" && !tunable[idx].pattern.MatchString(value) {
			return "", "", fmt.Errorf("%s 的值无效", key)
		}
		if gzip != "" && gzipDirective(key) {
			if key == "gzip" && value == "" {
				value = "off"
			}
			gzipValues[key] = value
		} else {
			mainValues[key] = value
		}
	}
	var err error
	main, err = tuneConfig(main, "", mainValues)
	if err != nil {
		return "", "", err
	}
	if len(gzipValues) != 0 {
		gzip, err = tuneConfig(gzip, "http", gzipValues)
	}
	return main, gzip, err
}

func statusSocket() string { return root() + "/status/metrics.sock" }

func statusListener() (string, error) {
	if len(statusSocket()) >= 108 {
		return "", fmt.Errorf("面板数据目录过长，无法创建 Nginx 统计套接字")
	}
	return nginxQuote("unix:" + statusSocket())
}

func WithStatusServer(conf string) (string, error) {
	if HasStatusServer(conf) {
		return conf, nil
	}
	listener, err := statusListener()
	if err != nil {
		return "", err
	}
	directives, err := configDirectives(conf, "")
	if err != nil {
		return "", err
	}
	for _, d := range directives {
		if d.block && d.scope == "" && d.name == "http" {
			block := "\n    # KunPanel: Nginx load status\n    server {\n" +
				"        listen " + listener + ";\n        server_name localhost;\n" +
				"        location = /nginx_status {\n            stub_status;\n            access_log off;\n        }\n    }\n"
			return editConfig(conf, []configEdit{{d.start + 1, d.start + 1, block}}), nil
		}
	}
	return "", fmt.Errorf("主配置缺少 http 块")
}

// WithCandidateInclude redirects an http-level include for syntax testing. A
// glob is expanded in its existing order, replacing only the selected file.
func WithCandidateInclude(conf, path, candidate string) (string, error) {
	directives, err := configDirectives(conf, "")
	if err != nil {
		return "", err
	}
	var edits []configEdit
	for _, d := range directives {
		if d.scope != "http" || d.name != "include" || len(d.spans) != 1 {
			continue
		}
		pattern := directiveValue(conf, d)
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(filepath.Dir(ConfigPath()), pattern)
		}
		pattern = filepath.Clean(pattern)
		matched, err := filepath.Match(pattern, path)
		if err != nil || !matched {
			continue
		}
		paths, err := filepath.Glob(pattern)
		if err != nil {
			return "", err
		}
		var includes []string
		for _, name := range paths {
			if name == path {
				name = candidate
			}
			quoted, err := nginxQuote(name)
			if err != nil {
				return "", err
			}
			includes = append(includes, "include "+quoted+";")
		}
		edits = append(edits, configEdit{d.start, d.end + 1, strings.Join(includes, "\n    ")})
	}
	if len(edits) == 0 {
		return "", fmt.Errorf("主配置未直接包含面板 Gzip 配置片段")
	}
	return editConfig(conf, edits), nil
}
