package procmgr

import (
	"time"

	"kunpanel/internal/util"
)

const SupervisorUser = "kunpanel-supervisor"
const supervisorComment = "KunPanel process supervisor"
const supervisorHome = "/nonexistent"

// EnsureSupervisorAccount is called on panel startup, including after an update.
func EnsureSupervisorAccount() error {
	if !GuardAvailable() {
		return nil
	}
	return util.EnsureSystemAccount(SupervisorUser, supervisorComment)
}

func SupervisorAccountReady() (bool, error) {
	return verifySupervisorAccount("/etc", util.RunWithTimeout)
}

func verifySupervisorAccount(dir string, run func(time.Duration, string, ...string) (string, error)) (bool, error) {
	return util.VerifySystemAccount(dir, SupervisorUser, supervisorComment, run)
}
