package nativenginx

import (
	"fmt"
	"strings"
)

const (
	protectedSiteURI       = `(^|/)(?:\.user\.ini|\.htaccess|\.htpasswd|\.env[^/]*|\.project|\.bashrc|\.bash_profile|\.bash_logout|\.DS_Store|\.gitignore|\.gitattributes|\.gitmodules|LICENSE|(?:README|CLAUDE|CONTRIBUTING|TODO|FAQ)\.md|CHANGELOG(?:\.md)?|composer\.(?:json|lock)|package(?:-lock)?\.json|yarn\.lock|pnpm-lock\.yaml|[^/]+\.(?:\w+~|swp|swo|bak(?:up)?|old|tmp|temp|log|sql(?:\.gz)?|csproj|sln)|docker-compose\.yml|docker\.env|Dockerfile|Cargo\.(?:toml|lock)|go\.(?:mod|sum)|phpunit\.xml|pom\.xml|build\.gradl|pyproject\.toml|requirements\.txt|application(?:-\w+)?\.(?:ya?ml|properties))$`
	protectedSiteDirectory = `(^|/)(?:\.(?:git|svn|hg|bzr|vscode|claude|idea|ssh|github|npm|yarn|pnpm|cache|husky|turbo|next|nuxt)|node_modules|runtime)(/|$)`
	protectedChallengeFile = `^/\.well-known/.*\.(?:php|jsp|py|js|css|lua|ts|go|zip|tar\.gz|rar|7z|sql|bak)$`
)

var siteProtectionRules = []struct{ pattern, status string }{
	{protectedChallengeFile, "403"},
	{protectedSiteURI, "404"},
	{protectedSiteDirectory, "404"},
}

func SiteFileProtection() string {
	var block strings.Builder
	block.WriteString("    # 站点敏感文件保护\n")
	for _, rule := range siteProtectionRules {
		fmt.Fprintf(&block, "    if ($uri ~* \"%s\") {\n        return %s;\n    }\n", rule.pattern, rule.status)
	}
	return block.String()
}

// ProtectSiteFiles puts the return-only rule before rewrites and locations.
// ACME's challenge namespace and ordinary site URLs do not match the rule.
func ProtectSiteFiles(conf string) (string, error) {
	parsed, err := configDirectives(conf, "")
	if err != nil {
		return "", err
	}
	var edits []configEdit
	for i, block := range parsed {
		if block.parent != -1 || !block.block || block.name != "server" {
			continue
		}
		if hasSiteProtection(conf, parsed, i) {
			continue
		}
		pos := block.start + 1
		rule := "\n" + SiteFileProtection()
		if pos < len(conf) && conf[pos] == '\n' {
			pos++
			rule = SiteFileProtection()
		} else if strings.HasPrefix(conf[pos:], "\r\n") {
			pos += 2
			rule = strings.ReplaceAll(SiteFileProtection(), "\n", "\r\n")
		}
		edits = append(edits, configEdit{pos, pos, rule})
	}
	return editConfig(conf, edits), nil
}

func hasSiteProtection(conf string, directives []configDirective, server int) bool {
	for i, rule := range siteProtectionRules {
		start := server + 1 + 2*i
		if start+1 >= len(directives) {
			return false
		}
		condition, action := directives[start], directives[start+1]
		if condition.parent != server || condition.name != "if" ||
			!strings.Contains(directiveValue(conf, condition), rule.pattern) || action.parent != start ||
			action.name != "return" || directiveValue(conf, action) != rule.status {
			return false
		}
	}
	return true
}
