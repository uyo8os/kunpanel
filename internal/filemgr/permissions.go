package filemgr

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type FileAccess struct {
	Permissions string `json:"permissions"`
	Owner       string `json:"owner,omitempty"`
	Group       string `json:"group,omitempty"`
}

type FilePermissionOptions struct {
	OwnershipSupported bool        `json:"ownership_supported"`
	Users              []string    `json:"users"`
	Groups             []string    `json:"groups"`
	Current            *FileAccess `json:"current,omitempty"`
	IsDir              bool        `json:"is_dir"`
	IsLink             bool        `json:"is_link"`
}

type FilePermissionChange struct {
	Paths     []string `json:"paths"`
	Mode      string   `json:"mode"`
	Owner     string   `json:"owner"`
	Group     string   `json:"group"`
	Recursive bool     `json:"recursive"`
}

type FilePermissionResult struct {
	Updated  int      `json:"updated"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Problems []string `json:"problems"`
}

func (r *FilePermissionResult) fail(path string, err error) {
	r.Failed++
	if len(r.Problems) < 20 {
		r.Problems = append(r.Problems, path+"："+err.Error())
	}
}

type ownershipLookup struct {
	owners map[uint32]string
	groups map[uint32]string
}

func newOwnershipLookup() ownershipLookup {
	return ownershipLookup{owners: map[uint32]string{}, groups: map[uint32]string{}}
}

func (c ownershipLookup) access(info os.FileInfo) FileAccess {
	mode := uint32(info.Mode().Perm())
	for _, flag := range []struct {
		osFlag os.FileMode
		bit    uint32
	}{{os.ModeSetuid, 0o4000}, {os.ModeSetgid, 0o2000}, {os.ModeSticky, 0o1000}} {
		if info.Mode()&flag.osFlag != 0 {
			mode |= flag.bit
		}
	}
	access := FileAccess{Permissions: fmt.Sprintf("%03o", mode)}
	uid, gid, ok := fileOwnerIDs(info)
	if !ok {
		return access
	}
	owner, exists := c.owners[uid]
	if !exists {
		owner = strconv.FormatUint(uint64(uid), 10)
		if entry, err := user.LookupId(owner); err == nil {
			owner = entry.Username
		}
		c.owners[uid] = owner
	}
	group, exists := c.groups[gid]
	if !exists {
		group = strconv.FormatUint(uint64(gid), 10)
		if entry, err := user.LookupGroupId(group); err == nil {
			group = entry.Name
		}
		c.groups[gid] = group
	}
	access.Owner, access.Group = owner, group
	return access
}

func PermissionOptions(path string) (FilePermissionOptions, error) {
	users, groups, err := localFileAccounts()
	result := FilePermissionOptions{OwnershipSupported: fileOwnershipSupported, Users: users, Groups: groups}
	if err != nil || path == "" {
		return result, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return result, err
	}
	access := newOwnershipLookup().access(info)
	result.Current, result.IsDir, result.IsLink = &access, info.IsDir(), info.Mode()&os.ModeSymlink != 0
	return result, nil
}

type modeEdit struct {
	absolute *uint32
	clauses  []modeClause
}

type modeClause struct {
	who   string
	op    byte
	flags string
}

var (
	octalMode    = regexp.MustCompile(`^[0-7]{1,4}$`)
	symbolicMode = regexp.MustCompile(`^([ugoa]+)([+=-])([rwxX]*)$`)
)

func parseMode(value string) (modeEdit, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return modeEdit{}, nil
	}
	if octalMode.MatchString(value) {
		bits, _ := strconv.ParseUint(value, 8, 32)
		mode := uint32(bits)
		return modeEdit{absolute: &mode}, nil
	}
	if len(value) > 128 {
		return modeEdit{}, fmt.Errorf("权限表达式过长")
	}
	var edit modeEdit
	for part := range strings.SplitSeq(value, ",") {
		match := symbolicMode.FindStringSubmatch(part)
		if match == nil || match[3] == "" && match[2] != "=" {
			return modeEdit{}, fmt.Errorf("请输入八进制权限（如 755）或符号权限（如 g+w）")
		}
		edit.clauses = append(edit.clauses, modeClause{who: match[1], op: match[2][0], flags: match[3]})
	}
	return edit, nil
}

func (edit modeEdit) apply(mode uint32, directory bool) uint32 {
	if edit.absolute != nil {
		return *edit.absolute
	}
	for _, clause := range edit.clauses {
		var mask, bits, flags uint32
		if strings.ContainsRune(clause.flags, 'r') {
			flags |= 4
		}
		if strings.ContainsRune(clause.flags, 'w') {
			flags |= 2
		}
		if strings.ContainsRune(clause.flags, 'x') || strings.ContainsRune(clause.flags, 'X') && (directory || mode&0o111 != 0) {
			flags |= 1
		}
		for i, who := range "ogu" {
			if strings.ContainsRune(clause.who, who) || strings.ContainsRune(clause.who, 'a') {
				mask |= 7 << (i * 3)
				bits |= flags << (i * 3)
			}
		}
		switch clause.op {
		case '+':
			mode |= bits
		case '-':
			mode &^= bits
		case '=':
			mode = mode&^mask | bits
		}
	}
	return mode
}

func resolveID(name string, group bool) (int, error) {
	if name == "" {
		return -1, nil
	}
	description := "所有者"
	if group {
		description = "用户组"
	}
	id := name
	if _, err := strconv.ParseUint(name, 10, 32); err != nil {
		if group {
			entry, err := user.LookupGroup(name)
			if err != nil {
				return -1, fmt.Errorf("用户组 %q 不存在", name)
			}
			id = entry.Gid
		} else {
			entry, err := user.Lookup(name)
			if err != nil {
				return -1, fmt.Errorf("所有者 %q 不存在", name)
			}
			id = entry.Uid
		}
	}
	value, err := strconv.ParseUint(id, 10, 32)
	if err != nil || value == 1<<32-1 || value > uint64(^uint(0)>>1) {
		return -1, fmt.Errorf("%s ID 无效", description)
	}
	return int(value), nil
}

func ChangePermissions(ctx context.Context, request FilePermissionChange) (FilePermissionResult, error) {
	var result FilePermissionResult
	if len(request.Paths) == 0 {
		return result, fmt.Errorf("请先选择要修改的文件或目录")
	}
	edit, err := parseMode(request.Mode)
	if err != nil {
		return result, err
	}
	owner, group := strings.TrimSpace(request.Owner), strings.TrimSpace(request.Group)
	if !fileOwnershipSupported && (owner != "" || group != "" || request.Recursive || len(edit.clauses) > 0) {
		return result, fmt.Errorf("当前系统仅支持逐项设置八进制权限")
	}
	uid, err := resolveID(owner, false)
	if err != nil {
		return result, err
	}
	gid, err := resolveID(group, true)
	if err != nil {
		return result, err
	}
	if edit.absolute == nil && len(edit.clauses) == 0 && uid == -1 && gid == -1 {
		return result, fmt.Errorf("请选择要修改的权限、所有者或用户组")
	}
	paths := make([]string, 0, len(request.Paths))
	seen := make(map[string]bool)
	for _, path := range request.Paths {
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return result, fmt.Errorf("请选择有效的绝对路径")
		}
		path = filepath.Clean(path)
		if request.Recursive && filepath.Dir(path) == path {
			return result, fmt.Errorf("请进入要修改的网站或项目目录，再应用到子目录")
		}
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		changePathPermissions(ctx, path, uid, gid, edit, request.Recursive, &result)
	}
	return result, ctx.Err()
}
