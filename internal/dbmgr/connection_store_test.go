package dbmgr

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"kunpanel/internal/appstore"
)

func TestDedicatedMySQLGrants(t *testing.T) {
	const own = "GRANT USAGE ON *.* TO `app`@`127.0.0.1`\nGRANT ALL PRIVILEGES ON `test\\_site`.* TO `app`@`127.0.0.1`"
	const scope = "`test\\_site`.*"
	if !dedicatedMySQLGrants(own, scope) {
		t.Fatal("account restricted to the selected database was rejected")
	}
	for _, extra := range []string{"GRANT SELECT ON `shared`.* TO `app`@`127.0.0.1`", "GRANT SELECT ON *.* TO `app`@`127.0.0.1`", "GRANT `shared_role`@`%` TO `app`@`127.0.0.1`"} {
		if dedicatedMySQLGrants(own+"\n"+extra, scope) {
			t.Fatalf("account with extra grant was accepted: %s", extra)
		}
	}
}

func TestConnectionStoreProtectsPasswords(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	if err := appstore.RegisterNativeMySQL(3308); err != nil {
		t.Fatal(err)
	}
	inst, ok := appstore.InstanceRecord("mysql")
	if !ok {
		t.Fatal("missing instance record")
	}
	record := storedConnection{
		Instance: instanceIdentity(inst), Database: "sample", User: "sample", SiteID: "site_first",
		Host: "127.0.0.1", Note: "website", Password: "SecretFixturePassword123!",
	}
	aead, err := connectionCipher(true)
	if err != nil {
		t.Fatal(err)
	}
	records := map[string]storedConnection{recordKey(inst, record.Database): record}
	if err := saveConnections(aead, records); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, connectionData)
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(record.Password)) {
		t.Fatalf("invalid encrypted connection file: %v", err)
	}
	list, err := ListConnections(inst.Key)
	if err != nil || len(list) != 1 || list[0].User != record.User {
		t.Fatalf("unexpected list: %v", err)
	}
	public, err := json.Marshal(list)
	if err != nil || bytes.Contains(public, []byte("password")) {
		t.Fatalf("connection list exposes password data: %v", err)
	}
	one, err := GetConnection(inst.Key, record.Database)
	if err != nil || one.Password != record.Password || one.Port != 3308 {
		t.Fatalf("cannot retrieve connection: %v", err)
	}
	retried, err := ProvisionConnection(inst.Key, record.Database, AccountOptions{SiteID: record.SiteID}, true)
	if err != nil || retried.Password != record.Password || retried.SiteID != record.SiteID {
		t.Fatalf("retry did not reuse the original account: %v", err)
	}
	if _, err := ProvisionConnection(inst.Key, record.Database, AccountOptions{SiteID: "site_other"}, true); err == nil {
		t.Fatal("another site was allowed to take over the connection")
	}
	if err := ReleaseSiteDatabase(inst.Key, record.Database, "site_other", true); err == nil {
		t.Fatal("another site was allowed to delete the database")
	}
	if err := ReleaseSiteDatabase(inst.Key, record.Database, "site_other", false); err != nil {
		t.Fatal(err)
	}
	stillOwned, err := GetConnection(inst.Key, record.Database)
	if err != nil || stillOwned.SiteID != record.SiteID {
		t.Fatalf("unrelated site changed the database association: %v", err)
	}
	if err := ReleaseSiteDatabase(inst.Key, record.Database, record.SiteID, false); err != nil {
		t.Fatal(err)
	}
	retained, err := GetConnection(inst.Key, record.Database)
	if err != nil || retained.SiteID != "" || retained.Password != record.Password {
		t.Fatalf("retaining the database lost its connection info: %v", err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConnections(); err == nil {
		t.Fatal("tampered ciphertext was accepted")
	}
}
