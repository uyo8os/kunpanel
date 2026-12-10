package nativenginx

import (
	"slices"
	"strconv"
	"strings"
)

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

// UpdateReportLogPaths renames only managed default server logs. Custom
// paths, access_log off, formats and location-level directives stay intact.
func UpdateReportLogPaths(conf string, paths, subdomainErrors map[string]string) (string, error) {
	blocks, err := siteBlocks(conf)
	if err != nil {
		return "", err
	}
	var edits []configEdit
	for _, block := range blocks {
		for _, name := range []string{"access_log", "error_log"} {
			for _, d := range block.fields[siteField{name: name}] {
				if next := paths[directiveValue(conf, d)]; next != "" && len(d.spans) > 0 {
					edits = append(edits, configEdit{d.spans[0][0], d.spans[0][1], strconv.Quote(next)})
				}
			}
		}
		if path := subdomainErrors[block.names]; path != "" && len(block.fields[siteField{name: "error_log"}]) == 0 {
			edits = append(edits, configEdit{block.end, block.end, "\n    error_log " + strconv.Quote(path) + ";\n"})
		}
	}
	return editConfig(conf, edits), nil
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
