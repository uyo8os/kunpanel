package nativenginx

import (
	"fmt"
	"slices"
	"strings"
)

type siteScope struct {
	server, location, directive string
}

// HasRootLocation reports whether a server snippet supplies the default prefix location.
func HasRootLocation(conf string) bool {
	directives, err := configDirectives(conf, "")
	if err != nil {
		return false
	}
	return slices.ContainsFunc(directives, func(d configDirective) bool {
		return d.parent == -1 && d.block && d.name == "location" &&
			len(d.spans) == 1 && directiveValue(conf, d) == "/"
	})
}

func siteServerName(names string) string {
	parts := strings.Fields(strings.ToLower(names))
	slices.Sort(parts)
	return strings.Join(parts, " ")
}

// SiteLogFile finds the vhost's explicit log location. An empty path with
// found=true represents access_log off.
func SiteLogFile(conf, domain, logType string) (path string, found bool, err error) {
	directives, err := configDirectives(conf, "")
	if err != nil {
		return "", false, err
	}
	want := siteServerName(domain)
	matches := make(map[int]bool)
	for _, d := range directives {
		if !d.block && d.scope == "server" && d.name == "server_name" &&
			siteServerName(directiveValue(conf, d)) == want {
			matches[d.parent] = true
		}
	}
	for _, d := range directives {
		if !d.block && d.scope == "server" && matches[d.parent] && d.name == logType+"_log" && len(d.spans) > 0 {
			d.spans = d.spans[:1]
			path := directiveValue(conf, d)
			if logType == "access" && path == "off" {
				return "", true, nil
			}
			return path, true, nil
		}
	}
	return "", false, nil
}

func siteSettingsDirectives(conf string) (map[siteScope][]configDirective, error) {
	directives, err := configDirectives(conf, "")
	if err != nil {
		return nil, err
	}
	serverNames := make(map[int]string)
	nameCount := make(map[string]int)
	tls := make(map[int]bool)
	for _, d := range directives {
		if d.scope != "server" || d.block {
			continue
		}
		switch d.name {
		case "server_name":
			name := siteServerName(directiveValue(conf, d))
			serverNames[d.parent] = name
			nameCount[name]++
		case "ssl_certificate":
			tls[d.parent] = true
		}
	}
	result := make(map[siteScope][]configDirective)
	for _, d := range directives {
		if d.block || (d.name != "root" && d.name != "index" && d.name != "proxy_pass") {
			continue
		}
		server, location := d.parent, ""
		switch d.scope {
		case "server/location":
			block := directives[server]
			server, location = block.parent, directiveValue(conf, block)
		case "server":
		default:
			continue
		}
		name, ok := serverNames[server]
		if !ok {
			continue
		}
		if nameCount[name] > 1 {
			name = fmt.Sprintf("%s (TLS=%t)", name, tls[server])
		}
		key := siteScope{name, location, d.name}
		result[key] = append(result[key], d)
	}
	return result, nil
}

// ApplySiteSettings applies the changes between two generated site configs to
// the corresponding directives in the active config. Hand-written and
// conflicting directives are preserved, and a conflict is returned to the UI.
func ApplySiteSettings(active, before, after string) (string, error) {
	old, err := siteSettingsDirectives(before)
	if err != nil {
		return "", err
	}
	next, err := siteSettingsDirectives(after)
	if err != nil {
		return "", err
	}
	actual, err := siteSettingsDirectives(active)
	if err != nil {
		return "", err
	}
	var edits []configEdit
	for key, updated := range next {
		prior := old[key]
		if len(prior) != len(updated) {
			return "", fmt.Errorf("无法定位站点的 %s 指令", key.directive)
		}
		for i, candidate := range updated {
			newValue := directiveValue(after, candidate)
			oldValue := directiveValue(before, prior[i])
			if newValue == oldValue {
				continue
			}
			live := actual[key]
			if len(updated) != 1 || len(live) != 1 || len(live[0].spans) == 0 {
				return "", fmt.Errorf("无法在当前配置定位 %s 的 %s 指令，请在「配置文件」中调整", key.server, key.directive)
			}
			value := directiveValue(active, live[0])
			if value == newValue {
				continue
			}
			if value != oldValue {
				return "", fmt.Errorf("%s 的 %s 已手动修改，请在「配置文件」中调整", key.server, key.directive)
			}
			args := make([]string, 0, len(candidate.spans))
			for _, span := range candidate.spans {
				args = append(args, after[span[0]:span[1]])
			}
			for j, span := range live[0].spans {
				replacement := ""
				if j < len(args) {
					replacement = args[j]
				}
				if j == len(live[0].spans)-1 && j+1 < len(args) {
					replacement = strings.Join(args[j:], " ")
				}
				edits = append(edits, configEdit{span[0], span[1], replacement})
			}
		}
	}
	return editConfig(active, edits), nil
}
