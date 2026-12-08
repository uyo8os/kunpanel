package websites

import (
	"fmt"
	"os"
	"path/filepath"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/nativephp"
)

const laravelRewrite = `location / {
    try_files $uri $uri/ /index.php$is_args$query_string;
}
`

const v2boardRewrite = `location /downloads {
}

location ~* \.(js|css)$ {
    expires 1h;
    access_log off;
    error_log /dev/null;
}

` + laravelRewrite

// SiteDatabase references a database provisioned for this site. Credentials
// are kept in the database manager's encrypted connection store.
type SiteDatabase struct {
	Instance string `json:"instance"`
	Name     string `json:"name"`
}

func deploymentRewrite(profile string) (string, error) {
	switch profile {
	case "":
		return "", nil
	case "laravel":
		return laravelRewrite, nil
	case "v2board":
		return v2boardRewrite, nil
	default:
		return "", fmt.Errorf("不支持的部署预设")
	}
}

func validateDeploymentFiles(site Site) error {
	if site.RunDir == "" || site.RunDir == "." || filepath.IsAbs(site.RunDir) || !pathWithin(".", site.RunDir) {
		return fmt.Errorf("请选择网站目录内的公开运行子目录，例如 public")
	}
	root, err := os.OpenRoot(site.Root)
	if err != nil {
		return fmt.Errorf("无法打开网站目录: %w", err)
	}
	defer root.Close()
	webRoot, err := root.OpenRoot(site.RunDir)
	if err != nil {
		return fmt.Errorf("运行目录 %s 不可用，请先上传项目并检查网站目录设置", site.RunDir)
	}
	defer webRoot.Close()
	index, err := webRoot.Stat("index.php")
	if err != nil || !index.Mode().IsRegular() {
		return fmt.Errorf("运行目录 %s 中找不到可用的 index.php，请先上传并解压项目", site.RunDir)
	}
	if site.DeployProfile != "" {
		autoload, err := root.Stat("vendor/autoload.php")
		if err != nil || !autoload.Mode().IsRegular() {
			return fmt.Errorf("项目缺少 vendor/autoload.php，请先安装 PHP 依赖")
		}
	}
	if site.DeployProfile == "v2board" {
		env, err := root.Stat(".env")
		if err != nil || !env.Mode().IsRegular() {
			return fmt.Errorf("V2Board 尚未生成 .env，请先执行项目安装脚本")
		}
	}
	return nil
}

func validateDeploymentRuntime(site Site) error {
	if nativenginx.Status() != "running" {
		return fmt.Errorf("原生 Nginx 未运行，请在应用商店启动服务")
	}
	minor, err := sitePHPMinor(site)
	if err != nil {
		return err
	}
	if nativephp.Status(minor) != "running" {
		return fmt.Errorf("PHP %s 未运行，请在应用商店启动服务", minor)
	}
	username, err := nativephp.WorkerUser(minor)
	if err != nil {
		return err
	}
	if err := checkExistingNativePHPSiteDirectory(siteDocumentRoot(site), username); err != nil {
		return err
	}
	if err := checkNativeNginxSocketAccess(nativephp.Socket(minor)); err != nil {
		return err
	}
	if site.DeployProfile == "v2board" {
		if minor == "8.3" || nativephp.CurrentVersion(minor) == "8.4.0" {
			return fmt.Errorf("V2Board 需要 PHP 8.4.1 或更新版本")
		}
		return nativephp.RequireCLIModules(minor, "bcmath", "curl", "mbstring", "pcntl", "pdo_mysql", "posix", "redis")
	}
	return nil
}

type DeploymentStatus struct {
	FilesError   string `json:"files_error,omitempty"`
	RuntimeError string `json:"runtime_error,omitempty"`
}

func CheckDeployment(site Site) DeploymentStatus {
	var status DeploymentStatus
	if err := validateDeploymentFiles(site); err != nil {
		status.FilesError = err.Error()
	}
	if err := validateDeploymentRuntime(site); err != nil {
		status.RuntimeError = err.Error()
	}
	return status
}

func RepairDeploymentPermissions(id string) ([]string, error) {
	site, err := GetSite(id)
	if err != nil {
		return nil, err
	}
	if site.Type != "php" || site.PHPMode != "native" {
		return nil, fmt.Errorf("此操作适用于原生 PHP 站点")
	}
	username, err := sitePHPUser(site)
	if err != nil {
		return nil, err
	}
	// Validate the project directory even before the public directory exists.
	site.DeployProfile = ""
	if err := setSiteDirectory(&site, site.Root, ""); err != nil {
		return nil, err
	}
	return repairDeploymentPermissions(site.Root, username)
}

func SetSiteDatabase(id string, database SiteDatabase) error {
	mu.Lock()
	defer mu.Unlock()
	load()
	for i, site := range list {
		if site.ID != id {
			continue
		}
		if site.Database != nil && *site.Database == database {
			return nil
		}
		list[i].Database = &database
		if err := save(); err != nil {
			list[i] = site
			return err
		}
		return nil
	}
	return fmt.Errorf("站点不存在")
}
