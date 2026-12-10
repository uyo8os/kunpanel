package nativenginx

import (
	"fmt"
	"slices"
	"strings"
)

type siteField struct {
	location string
	name     string
}

const SiteWAFVariable = "$kunpanel_site_waf"

var siteWAFState = siteField{name: "set " + SiteWAFVariable}
var siteWAFHook = siteField{name: "access_by_lua_file"}

type siteBlock struct {
	configDirective
	names  string
	tls    bool
	fields map[siteField][]configDirective
}

func siteBlocks(conf string) ([]siteBlock, error) {
	directives, err := configDirectives(conf, "")
	if err != nil {
		return nil, err
	}
	positions := make(map[int]int)
	var blocks []siteBlock
	for i, d := range directives {
		if d.parent == -1 && d.block && d.name == "server" {
			positions[i] = len(blocks)
			blocks = append(blocks, siteBlock{configDirective: d, fields: make(map[siteField][]configDirective)})
		}
	}
	for _, d := range directives {
		if d.block {
			continue
		}
		server, location := d.parent, ""
		if d.scope == "server/location" {
			block := directives[d.parent]
			server, location = block.parent, directiveValue(conf, block)
		} else if d.scope != "server" {
			continue
		}
		index, ok := positions[server]
		if !ok {
			continue
		}
		block := &blocks[index]
		key := siteField{location, d.name}
		switch d.name {
		case "server_name":
			block.names = siteServerName(directiveValue(conf, d))
		case "listen":
			if slices.Contains(strings.Fields(directiveValue(conf, d)), "ssl") {
				block.tls = true
				key.name = "listen ssl"
			}
		case "access_log", "error_log":
			if len(d.spans) > 0 {
				d.spans = d.spans[:1]
			}
		case "root", "index", "proxy_pass", "fastcgi_pass":
		case "access_by_lua_file":
			if location != "" {
				continue
			}
		case "set":
			if location != "" || len(d.spans) != 2 || conf[d.spans[0][0]:d.spans[0][1]] != SiteWAFVariable {
				continue
			}
			key = siteWAFState
			d.spans = d.spans[1:]
		case "proxy_set_header":
			if len(d.spans) < 2 || !strings.EqualFold(conf[d.spans[0][0]:d.spans[0][1]], "Host") {
				continue
			}
			d.spans = d.spans[1:]
			key.name = "proxy_set_header Host"
		default:
			continue
		}
		block.fields[key] = append(block.fields[key], d)
	}
	return blocks, nil
}

func matchingSiteBlock(blocks []siteBlock, expected siteBlock) (siteBlock, error) {
	var nameMatches, roleMatches []siteBlock
	for _, block := range blocks {
		if block.names == expected.names {
			nameMatches = append(nameMatches, block)
			if block.tls == expected.tls {
				roleMatches = append(roleMatches, block)
			}
		}
	}
	if len(roleMatches) == 1 {
		return roleMatches[0], nil
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	return siteBlock{}, fmt.Errorf("无法在当前配置唯一定位站点 %s，请检查「配置文件」", expected.names)
}

func siteFieldValues(conf string, ds []configDirective) []string {
	values := make([]string, 0, len(ds))
	for _, d := range ds {
		values = append(values, directiveValue(conf, d))
	}
	return values
}

// ApplySiteSettings maps generated vhosts to the live vhosts before editing
// their domain, port or runtime. Unrelated directives stay in place.
func ApplySiteSettings(active, before, after string) (string, error) {
	if before == after {
		return active, nil
	}
	if active == before {
		return after, nil
	}
	old, err := siteBlocks(before)
	if err != nil {
		return "", err
	}
	next, err := siteBlocks(after)
	if err != nil {
		return "", err
	}
	actual, err := siteBlocks(active)
	if err != nil {
		return "", err
	}
	if len(old) == 0 || len(next) == 0 || len(old)-len(next) > 1 || len(next)-len(old) > 1 {
		return "", fmt.Errorf("站点配置结构已变化，请在「配置文件」中调整")
	}
	var edits []configEdit
	for i := 0; i < min(len(old), len(next)); i++ {
		prior, updated := old[i], next[i]
		if before[prior.headerStart:prior.end+1] == after[updated.headerStart:updated.end+1] {
			continue
		}
		live, err := matchingSiteBlock(actual, prior)
		if err != nil {
			return "", err
		}
		fields, err := patchSiteBlock(active, before, after, live, prior, updated)
		if err != nil {
			return "", err
		}
		edits = append(edits, fields...)
	}
	if len(old) > len(next) {
		redirect := old[len(old)-1]
		live, err := matchingSiteBlock(actual, redirect)
		if err != nil || active[live.headerStart:live.end+1] != before[redirect.headerStart:redirect.end+1] {
			return "", fmt.Errorf("HTTP 跳转配置已手动修改，请在「配置文件」中调整")
		}
		edits = append(edits, configEdit{live.headerStart, live.end + 1, ""})
	} else if len(next) > len(old) {
		redirect := next[len(next)-1]
		edits = append(edits, configEdit{len(active), len(active), "\n\n" + after[redirect.headerStart:redirect.end+1] + "\n"})
	}
	return editConfig(active, edits), nil
}

func patchSiteBlock(active, before, after string, live, prior, updated siteBlock) ([]configEdit, error) {
	wafChanged := !slices.Equal(siteFieldValues(before, prior.fields[siteWAFState]), siteFieldValues(after, updated.fields[siteWAFState]))
	keys := make(map[siteField]bool)
	for key := range prior.fields {
		keys[key] = true
	}
	for key := range updated.fields {
		keys[key] = true
	}
	var edits []configEdit
	for key := range keys {
		oldFields, newFields, liveFields := prior.fields[key], updated.fields[key], live.fields[key]
		was, now := siteFieldValues(before, oldFields), siteFieldValues(after, newFields)
		wafField := wafChanged && (key == siteWAFState || key == siteWAFHook)
		if !wafField && slices.Equal(was, now) {
			continue
		}
		got := siteFieldValues(active, liveFields)
		if slices.Equal(got, now) {
			continue
		}
		if wafField && len(newFields) == 1 && len(liveFields) == 0 {
			field := newFields[0]
			position := live.start + 1
			edits = append(edits, configEdit{position, position, "\n    " + after[field.start:field.end+1] + "\n"})
			continue
		}
		if key == siteWAFState && wafChanged && len(newFields) == 0 && len(liveFields) == 1 && slices.Equal(got, was) {
			field := liveFields[0]
			edits = append(edits, configEdit{field.start, field.end + 1, ""})
			continue
		}
		log := key.name == "access_log" || key.name == "error_log"
		matches := slices.Equal(got, was) || key.name == "server_name" && len(got) == 1 && len(was) == 1 && siteServerName(got[0]) == siteServerName(was[0])
		if key == siteWAFState && len(got) == 1 && got[0] == "1" && len(was) == 1 &&
			strings.HasPrefix(was[0], "1:") && strings.HasSuffix(was[0], ":") {
			matches = true // Explicitly enabled vhosts from before site IDs.
		}
		if log && !matches {
			continue // preserve the site's explicit logging choices
		}
		if matches && key.name == "listen" {
			for i := 0; i < min(len(liveFields), len(newFields)); i++ {
				edits = append(edits, siteSettingEdits(after, liveFields[i], newFields[i])...)
			}
			if len(liveFields) > len(newFields) {
				for _, field := range liveFields[len(newFields):] {
					edits = append(edits, configEdit{field.start, field.end + 1, ""})
				}
			} else if len(newFields) > len(liveFields) {
				var extra strings.Builder
				for _, field := range newFields[len(liveFields):] {
					extra.WriteString("\n    " + after[field.start:field.end+1])
				}
				position := live.start + 1
				if len(liveFields) > 0 {
					position = liveFields[len(liveFields)-1].end + 1
				}
				edits = append(edits, configEdit{position, position, extra.String()})
			}
			continue
		}
		if !matches || len(oldFields) > 1 || len(newFields) > 1 {
			return nil, fmt.Errorf("%s 的 %s 指令与面板设置冲突，请在「配置文件」中调整", prior.names, key.name)
		}
		switch {
		case len(liveFields) == 1 && len(newFields) == 1 && len(liveFields[0].spans) != 0:
			edits = append(edits, siteSettingEdits(after, liveFields[0], newFields[0])...)
		default:
			return nil, fmt.Errorf("无法保留手写配置并变更 %s，请在「配置文件」中调整", key.name)
		}
	}
	return edits, nil
}

func siteSettingEdits(updated string, previous, next configDirective) []configEdit {
	args := make([]string, 0, len(next.spans))
	for _, span := range next.spans {
		args = append(args, updated[span[0]:span[1]])
	}
	var edits []configEdit
	for i, span := range previous.spans {
		replacement := ""
		if i < len(args) {
			replacement = args[i]
		}
		if i == len(previous.spans)-1 && i+1 < len(args) {
			replacement = strings.Join(args[i:], " ")
		}
		edits = append(edits, configEdit{span[0], span[1], replacement})
	}
	return edits
}
