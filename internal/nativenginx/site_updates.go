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

func matchingSiteBlock(blocks, template []siteBlock, index int) (siteBlock, error) {
	expected := template[index]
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
		// A manually added TLS listener is OK for a single vhost. When the
		// template also has an HTTP redirect, never reuse one for the other.
		for i, other := range template {
			if i != index && other.names == expected.names {
				return siteBlock{}, fmt.Errorf("无法区分 %s 的 HTTPS 与 HTTP 跳转配置，请检查「配置文件」", expected.names)
			}
		}
		return nameMatches[0], nil
	}
	return siteBlock{}, fmt.Errorf("无法在当前配置唯一定位站点 %s，请检查「配置文件」", expected.names)
}

type configTree struct {
	text       string
	directives []configDirective
	children   map[int][]int
}

func parseConfigTree(text string) (configTree, error) {
	ds, err := configDirectives(text, "")
	tree := configTree{text: text, directives: ds, children: make(map[int][]int)}
	for i, d := range ds {
		tree.children[d.parent] = append(tree.children[d.parent], i)
	}
	return tree, err
}

func (t configTree) value(d configDirective) string {
	if d.block {
		return t.text[d.headerStart : d.end+1]
	}
	return directiveValue(t.text, d)
}

func (t configTree) fields(parent int) (map[string][]configDirective, []string) {
	fields := make(map[string][]configDirective)
	var order []string
	for _, i := range t.children[parent] {
		d := t.directives[i]
		if !d.block {
			d.headerStart = d.start
		}
		if parent == -1 && d.name == "server" && d.block {
			continue
		}
		key := d.name
		switch {
		case d.block:
			key += " " + directiveValue(t.text, d)
		case d.name == "listen" && slices.Contains(strings.Fields(directiveValue(t.text, d)), "ssl"):
			key += " ssl"
		case len(d.spans) > 1 && (d.name == "proxy_set_header" || d.name == "fastcgi_param" || d.name == "add_header" || d.name == "set"):
			first := d.spans[0]
			arg := strings.Trim(t.text[first[0]:first[1]], "'\"")
			if d.name == "proxy_set_header" || d.name == "add_header" {
				arg = strings.ToLower(arg)
			}
			key += " " + arg
			d.spans = d.spans[1:]
		case (d.name == "access_log" || d.name == "error_log") && len(d.spans) > 0:
			d.spans = d.spans[:1]
		}
		if _, ok := fields[key]; !ok {
			order = append(order, key)
		}
		fields[key] = append(fields[key], d)
	}
	return fields, order
}

func (t configTree) values(ds []configDirective) []string {
	values := make([]string, 0, len(ds))
	for _, d := range ds {
		values = append(values, t.value(d))
	}
	return values
}

func (t configTree) blockIndex(d configDirective) int {
	for i, candidate := range t.directives {
		if candidate.block && candidate.start == d.start {
			return i
		}
	}
	return -1
}

type siteConfigMerge struct {
	live, before, after configTree
	edits               []configEdit
}

// ApplySiteSettings applies changes in the generated configuration to the
// active file. Unchanged directives and user-created blocks remain untouched.
func ApplySiteSettings(active, before, after string) (string, error) {
	if before == after || active == after {
		return active, nil
	}
	if active == before {
		return after, nil
	}
	liveTree, err := parseConfigTree(active)
	if err != nil {
		return "", err
	}
	oldTree, err := parseConfigTree(before)
	if err != nil {
		return "", err
	}
	newTree, err := parseConfigTree(after)
	if err != nil {
		return "", err
	}
	merge := siteConfigMerge{live: liveTree, before: oldTree, after: newTree}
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
	if len(old) == 0 || len(next) == 0 {
		return "", fmt.Errorf("无法定位站点配置")
	}
	// The main vhost can change its domain and TLS state. Match additional
	// vhosts by domain, including the independent HTTP redirect.
	role := func(blocks []siteBlock, i int) string {
		if i == 0 {
			return "main"
		}
		if blocks[i].names == blocks[0].names {
			return "redirect"
		}
		return "sub:" + blocks[i].names
	}
	remaining := make(map[string]siteBlock)
	var addedBlocks strings.Builder
	for i, block := range next {
		remaining[role(next, i)] = block
	}
	matched := make(map[int]bool)
	for i, prior := range old {
		key := role(old, i)
		updated, exists := remaining[key]
		delete(remaining, key)
		current, err := matchingSiteBlock(actual, old, i)
		if err != nil {
			if exists && oldTree.value(prior.configDirective) == newTree.value(updated.configDirective) {
				continue
			}
			return "", err
		}
		matched[current.start] = true
		if exists && oldTree.value(prior.configDirective) == newTree.value(updated.configDirective) {
			continue
		}
		// Keep untouched auxiliary blocks byte-identical to the template.
		// Otherwise whitespace from incremental edits looks like a manual
		// modification when a subdomain or redirect is later removed.
		if i != 0 && liveTree.value(current.configDirective) == oldTree.value(prior.configDirective) {
			replacement := ""
			if exists {
				replacement = newTree.value(updated.configDirective)
			}
			merge.edits = append(merge.edits, configEdit{current.headerStart, current.end + 1, replacement})
			continue
		}
		if !exists {
			return "", fmt.Errorf("%s 的 server 块已手动修改，请在「配置文件」中调整", prior.names)
		}
		if err := merge.scope(liveTree.blockIndex(current.configDirective), oldTree.blockIndex(prior.configDirective), newTree.blockIndex(updated.configDirective)); err != nil {
			return "", fmt.Errorf("%s: %w", prior.names, err)
		}
	}
	for i, block := range next {
		if _, ok := remaining[role(next, i)]; !ok {
			continue
		}
		for _, current := range actual {
			if !matched[current.start] && current.names == block.names && current.tls == block.tls {
				return "", fmt.Errorf("%s 的 server 块已存在，请在「配置文件」中调整", block.names)
			}
		}
		addedBlocks.WriteString("\n\n" + newTree.value(block.configDirective) + "\n")
	}
	if err := merge.scope(-1, -1, -1); err != nil {
		return "", err
	}
	if addedBlocks.Len() > 0 {
		merge.edits = append(merge.edits, configEdit{len(active), len(active), addedBlocks.String()})
	}
	return editConfig(active, merge.edits), nil
}

// ApplySiteFragment keeps the exact text and order of user-supplied rewrite
// rules. The generated parts of the vhost (including its default location)
// are merged separately so a custom location is never silently replaced.
func ApplySiteFragment(active, before, after, oldFragment, newFragment, insertBefore string) (string, error) {
	if active == before {
		return after, nil
	}
	const marker = "# KunPanel fragment editing"
	placeholder := marker + "\n"
	for strings.Contains(active, placeholder) {
		placeholder = "# " + placeholder
	}
	if oldFragment != "" {
		if strings.Count(active, oldFragment) != 1 {
			return "", fmt.Errorf("原规则已在「配置文件」中手动修改，请直接在该处调整")
		}
		active = strings.Replace(active, oldFragment, placeholder, 1)
		before = strings.Replace(before, oldFragment, "", 1)
	}
	if newFragment != "" {
		after = strings.Replace(after, newFragment, "", 1)
	}
	merged, err := ApplySiteSettings(active, before, after)
	if err != nil {
		return "", err
	}
	if oldFragment != "" {
		return strings.Replace(merged, placeholder, newFragment, 1), nil
	}
	if newFragment == "" {
		return merged, nil
	}
	expected, err := siteBlocks(after)
	if err != nil {
		return "", err
	}
	actual, err := siteBlocks(merged)
	if err != nil {
		return "", err
	}
	if len(expected) == 0 {
		return "", fmt.Errorf("无法定位站点配置")
	}
	main, err := matchingSiteBlock(actual, expected, 0)
	if err != nil {
		return "", err
	}
	position := main.end
	if insertBefore != "" {
		if i := strings.Index(merged[main.start:main.end], insertBefore); i >= 0 {
			position = main.start + i
		}
	}
	return merged[:position] + "\n" + newFragment + merged[position:], nil
}

func (m *siteConfigMerge) scope(liveParent, oldParent, newParent int) error {
	live, _ := m.live.fields(liveParent)
	old, oldOrder := m.before.fields(oldParent)
	next, order := m.after.fields(newParent)
	keys := append([]string(nil), order...)
	for _, key := range oldOrder {
		if _, ok := next[key]; !ok {
			keys = append(keys, key)
		}
	}
	wafKey := "set " + SiteWAFVariable
	wafChanged := !slices.Equal(m.before.values(old[wafKey]), m.after.values(next[wafKey]))
	insertions := make(map[int]string)
	for keyIndex, key := range keys {
		prior, updated, current := old[key], next[key], live[key]
		was, now, got := m.before.values(prior), m.after.values(updated), m.live.values(current)
		wafField := wafChanged && (key == wafKey || key == "access_by_lua_file")
		if (!wafField && slices.Equal(was, now)) || slices.Equal(got, now) {
			continue
		}
		if len(prior) == 1 && len(updated) == 1 && len(current) == 1 && prior[0].block && updated[0].block && current[0].block {
			if err := m.scope(m.live.blockIndex(current[0]), m.before.blockIndex(prior[0]), m.after.blockIndex(updated[0])); err != nil {
				return err
			}
			continue
		}
		matches := slices.Equal(got, was) || key == "server_name" && len(got) == 1 && len(was) == 1 && siteServerName(got[0]) == siteServerName(was[0])
		if key == wafKey && len(got) == 1 && got[0] == "1" && len(was) == 1 && strings.HasPrefix(was[0], "1:") && strings.HasSuffix(was[0], ":") {
			matches = true
		}
		if (key == "access_log" || key == "error_log") && !matches {
			continue
		}
		if !matches && !(wafField && len(current) == 0 && len(updated) == 1) {
			return fmt.Errorf("%s 指令与手写配置冲突，请在「配置文件」中调整", key)
		}
		for i := 0; i < min(len(current), len(updated)); i++ {
			a, b := current[i], updated[i]
			if a.block || b.block || len(a.spans) == 0 {
				m.edits = append(m.edits, configEdit{a.headerStart, a.end + 1, m.after.text[b.headerStart : b.end+1]})
			} else {
				m.edits = append(m.edits, siteSettingEdits(m.after.text, a, b)...)
			}
		}
		for i := len(updated); i < len(current); i++ {
			d := current[i]
			m.edits = append(m.edits, configEdit{d.headerStart, d.end + 1, ""})
		}
		if len(updated) > len(current) {
			// Keep new directives in template order.
			position, indent := 0, ""
			if liveParent >= 0 {
				parent := m.live.directives[liveParent]
				position = parent.end
				indent = lineIndent(m.live.text, parent.headerStart) + "    "
			}
			text := ""
			if len(current) > 0 {
				position = current[len(current)-1].end + 1
				indent = lineIndent(m.live.text, current[0].headerStart)
				for _, d := range updated[len(current):] {
					text += "\n" + indent + m.after.text[d.headerStart:d.end+1]
				}
			} else {
				// Match the order of the generated configuration, including
				// regex locations and the rewrite module's sequential rules.
				for _, following := range keys[keyIndex+1:] {
					if len(next[following]) > 0 && len(live[following]) > 0 {
						position = live[following][0].headerStart
						indent = lineIndent(m.live.text, position)
						break
					}
				}
				for _, d := range updated {
					text += m.after.text[d.headerStart:d.end+1] + "\n" + indent
				}
				text = "\n" + indent + text
			}
			insertions[position] += text
		}
	}
	for position, text := range insertions {
		m.edits = append(m.edits, configEdit{position, position, text})
	}
	return nil
}

func lineIndent(conf string, position int) string {
	line := conf[strings.LastIndex(conf[:position], "\n")+1 : position]
	if strings.TrimSpace(line) == "" {
		return line
	}
	return "    "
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
