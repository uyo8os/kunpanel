package websites

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// DomainBinding records the HTTP port entered with a domain. Generated Nginx
// configurations share the server names across a site's listeners.
type DomainBinding struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

func bindSiteDomains(site *Site, input string) error {
	tokens := strings.FieldsFunc(input, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	if len(tokens) == 0 || len(tokens) > 10 {
		return validateDomains(strings.Join(tokens, " "))
	}
	primary := site.Port
	var bindings []DomainBinding
	var names []string
	for _, token := range tokens {
		name, suffix, explicit := strings.Cut(token, ":")
		port := primary
		if explicit && site.Type != "proxy" {
			var err error
			port, err = strconv.Atoi(suffix)
			if err != nil || port < 1 || port > 65535 {
				return fmt.Errorf("域名 %q 的端口须在 1 到 65535 之间", name)
			}
		} else if explicit {
			name = token
		}
		if err := validateDomains(name); err != nil {
			return err
		}
		if len(bindings) == 0 {
			primary = port
		}
		name = strings.ToLower(name)
		binding := DomainBinding{Name: name, Port: port}
		if slices.Contains(bindings, binding) {
			continue
		}
		bindings = append(bindings, binding)
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	site.Port, site.Domain, site.Alias = primary, strings.Join(names, " "), names[0]
	site.DomainBindings = nil
	if slices.ContainsFunc(bindings, func(entry DomainBinding) bool { return entry.Port != primary }) {
		site.DomainBindings = bindings
	}
	return nil
}

func siteHTTPPorts(site Site) []int {
	ports := []int{site.Port}
	if site.Type == "proxy" {
		return ports
	}
	for _, binding := range site.DomainBindings {
		if !slices.Contains(ports, binding.Port) {
			ports = append(ports, binding.Port)
		}
	}
	return ports
}

func updatePrimarySitePort(site *Site, port int) {
	if site.Port == port {
		return
	}
	var updated []DomainBinding
	for _, binding := range site.DomainBindings {
		if binding.Port == site.Port {
			binding.Port = port
		}
		if !slices.Contains(updated, binding) {
			updated = append(updated, binding)
		}
	}
	site.DomainBindings = nil
	if slices.ContainsFunc(updated, func(binding DomainBinding) bool { return binding.Port != port }) {
		site.DomainBindings = updated
	}
	site.Port = port
}
