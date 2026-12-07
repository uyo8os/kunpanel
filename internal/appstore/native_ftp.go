package appstore

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"kunpanel/internal/nativeftp"
)

const NativeFTPKey = "pure-ftpd-native"

func HasNativeFTP() bool {
	inst, ok := InstanceRecord(NativeFTPKey)
	return ok && inst.InstallMode == "native"
}

func refreshNativeFTP(inst *Instance) {
	inst.Status = nativeftp.Status()
	inst.Params = map[string]string{"Version": nativeftp.Version()}
	if settings, _, err := nativeftp.ReadSettings(); err == nil {
		inst.Params["Port"] = strconv.Itoa(settings.Port)
	}
}

func RegisterNativeFTP() error {
	installMu.Lock()
	defer installMu.Unlock()
	list := loadInstances()
	maxID := 0
	for _, inst := range list {
		if inst.Key == NativeFTPKey {
			return fmt.Errorf("Pure-FTPd 已登记安装")
		}
		if id, err := strconv.Atoi(inst.ID); err == nil && id > maxID {
			maxID = id
		}
	}
	inst := Instance{
		ID: strconv.Itoa(maxID + 1), Key: NativeFTPKey, Name: "Pure-FTPd", InstallMode: "native",
		Dir: filepath.Dir(nativeftp.ConfigPath()), CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	refreshNativeFTP(&inst)
	return saveInstances(append(list, inst))
}

func ForgetNativeFTP() error {
	installMu.Lock()
	defer installMu.Unlock()
	list := loadInstances()
	for i, inst := range list {
		if inst.Key == NativeFTPKey && inst.InstallMode == "native" {
			return saveInstances(append(list[:i], list[i+1:]...))
		}
	}
	return nil
}
