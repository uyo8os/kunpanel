//go:build !linux

package terminalx

import "net/http"

func SiteTerminalAvailable() bool { return false }

func HandleSite(w http.ResponseWriter, r *http.Request, site, directory, username, php string) {
	http.Error(w, "站点终端需要 Linux", http.StatusServiceUnavailable)
}
