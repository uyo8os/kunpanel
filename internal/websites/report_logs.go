package websites

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/util"
)

func reportLogName(site Site, subdomain, kind string) string {
	base := siteLogName(site.Domain)
	if site.ID != "" {
		base = "kp~" + siteLogName(site.ID)
		if subdomain != "" {
			base += "." + siteLogName(subdomain)
		}
	} else if subdomain != "" {
		base += "." + strings.SplitN(subdomain, ".", 2)[0]
	}
	return base + "." + kind + ".log"
}

// EnsureSiteReportLogs gives existing managed site logs stable filenames
// without modifying log data or replacing user-written vhost configuration.
func EnsureSiteReportLogs() error {
	mode := DetectNginx()
	if mode.Mode == "none" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	load()
	type change struct {
		path string
		data []byte
		mode os.FileMode
	}
	dir := siteNginxLogDir(mode)
	var changes []change
	restore := func(cause error) error {
		for _, old := range changes {
			cause = errors.Join(cause, util.AtomicWrite(old.path, old.data, old.mode))
		}
		return cause
	}
	for _, site := range list {
		if !site.Enabled || site.ID == "" {
			continue
		}
		path := filepath.Join(confDir(), site.ID+".conf")
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return restore(err)
		}
		if !st.Mode().IsRegular() {
			continue
		}
		old, err := os.ReadFile(path)
		if err != nil {
			return restore(err)
		}
		paths, subErrors := make(map[string]string), make(map[string]string)
		for _, kind := range []string{"access", "error"} {
			paths[filepath.Join(dir, siteLogName(site.Domain)+"."+kind+".log")] = filepath.Join(dir, reportLogName(site, "", kind))
		}
		for _, sub := range site.Subs {
			base := siteLogName(site.Domain) + "." + strings.SplitN(sub.SubDomain, ".", 2)[0]
			paths[filepath.Join(dir, base+".access.log")] = filepath.Join(dir, reportLogName(site, sub.SubDomain, "access"))
			subErrors[strings.ToLower(sub.SubDomain)] = filepath.Join(dir, reportLogName(site, sub.SubDomain, "error"))
		}
		next, err := nativenginx.UpdateReportLogPaths(string(old), paths, subErrors)
		if err != nil || next == string(old) {
			continue
		}
		if err := util.AtomicWriteString(path, next, st.Mode().Perm()); err != nil {
			return restore(err)
		}
		changes = append(changes, change{path, old, st.Mode().Perm()})
	}
	if len(changes) == 0 {
		return nil
	}
	if mode.Target == ManagedNginxBinary() && nativenginx.Status() != "running" {
		out, err := util.RunWithTimeout(20*time.Second, mode.Target, "-p", managedNginxPrefix()+string(filepath.Separator), "-c", managedNginxConfig(), "-t")
		if err != nil {
			return restore(fmt.Errorf("网站报表日志配置检测失败：%s", strings.TrimSpace(out)))
		}
		return nil
	}
	if err := Reload(); err != nil {
		return restore(err)
	}
	return nil
}

type ReportSite struct {
	Site
	Access, Errors []string
	SharedHistory  bool
}

// ReportSites maps logs by site ID, keeping legacy files only when their
// filename can be attributed to a single site.
func ReportSites() ([]ReportSite, error) {
	sites, err := List()
	if err != nil {
		return nil, err
	}
	mode := DetectNginx()
	nginxDir := siteNginxLogDir(mode)
	localDir := nginxDir
	if mode.Mode != "host" {
		localDir = filepath.Join(baseDir(), "logs")
	}
	result := make([]ReportSite, 0, len(sites))
	owners := make(map[string]string)
	for _, site := range sites {
		row := ReportSite{Site: site}
		conf, _ := os.ReadFile(filepath.Join(confDir(), site.ID+".conf"))
		for _, kind := range []string{"access", "error"} {
			names := []string{reportLogName(site, "", kind), siteLogName(site.Domain) + "." + kind + ".log"}
			for _, sub := range site.Subs {
				names = append(names, reportLogName(site, sub.SubDomain, kind))
				if kind == "access" {
					label := strings.SplitN(sub.SubDomain, ".", 2)[0]
					names = append(names, siteLogName(site.Domain)+"."+label+".access.log")
				}
			}
			if len(conf) > 0 {
				domains := []string{site.Domain}
				for _, sub := range site.Subs {
					domains = append(domains, sub.SubDomain)
				}
				for _, domain := range domains {
					custom, _, _ := nativenginx.SiteLogFile(string(conf), domain, kind)
					if filepath.IsAbs(custom) && filepath.Dir(filepath.Clean(custom)) == nginxDir {
						name := filepath.Base(custom)
						if name != "access.log" && name != "error.log" {
							names = append(names, name)
						}
					}
				}
			}
			slices.Sort(names)
			names = slices.Compact(names)
			for _, name := range names {
				path := filepath.Join(localDir, name)
				if owner, exists := owners[path]; exists && owner != site.ID {
					owners[path] = ""
				} else if !exists {
					owners[path] = site.ID
				}
				if kind == "access" {
					row.Access = append(row.Access, path)
				} else {
					row.Errors = append(row.Errors, path)
				}
			}
		}
		result = append(result, row)
	}
	for i := range result {
		site := &result[i]
		shared := func(path string) bool {
			if owners[path] == site.ID {
				return false
			}
			site.SharedHistory = true
			return true
		}
		site.Access = slices.DeleteFunc(site.Access, shared)
		site.Errors = slices.DeleteFunc(site.Errors, shared)
	}
	return result, nil
}
