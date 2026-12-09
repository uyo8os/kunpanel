package server

import (
	"io"
	"net/http"
	"os/user"

	"kunpanel/internal/taskx"
	"kunpanel/internal/websites"
)

func (s *Server) handleSiteProject(w http.ResponseWriter, r *http.Request) {
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	details, err := siteProjectDetails(site)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, details)
}

func siteProjectDetails(site websites.Site) (map[string]string, error) {
	owner, err := websites.ProjectFileUser(site)
	if err != nil {
		return nil, err
	}
	details := map[string]string{"id": site.ID, "root": site.Root, "alias": site.Alias, "user": owner}
	if account, err := user.Lookup(owner); err == nil {
		if group, err := user.LookupGroupId(account.Gid); err == nil {
			details["group"] = group.Name
		}
	}
	return details, nil
}

func (s *Server) handleSiteProjectGit(w http.ResponseWriter, r *http.Request) {
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	if _, err := websites.ProjectFileUser(site); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var source websites.ProjectGitSource
	if readJSON(r, &source) != nil {
		Fail(w, http.StatusBadRequest, "Git 仓库参数无效")
		return
	}
	if err := source.Validate(); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	task, err := taskx.M.Start("site-git-"+site.ID, func(log io.Writer) error {
		unlock := lockAppOp("site-import:" + site.ID)
		defer unlock()
		return websites.ImportGitProject(site, source, log)
	})
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, map[string]string{"task_id": task.ID})
}

func (s *Server) handleSiteProjectArchive(w http.ResponseWriter, r *http.Request) {
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	if _, err := websites.ProjectFileUser(site); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		Fail(w, http.StatusBadRequest, "压缩包上传解析失败："+err.Error())
		return
	}
	defer r.MultipartForm.RemoveAll()
	archive, header, err := r.FormFile("file")
	if err != nil {
		Fail(w, http.StatusBadRequest, "请选择项目压缩包")
		return
	}
	defer archive.Close()
	unlock := lockAppOp("site-import:" + site.ID)
	defer unlock()
	if err := websites.ImportArchiveProject(site, archive, header.Size, header.Filename, r.FormValue("strip_outer") == "1"); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]string{"root": site.Root})
}
