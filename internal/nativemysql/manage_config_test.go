package nativemysql

import (
	"strings"
	"testing"
)

func TestEditMySQLSettingsKeepsOtherOptions(t *testing.T) {
	input := "# my.cnf\n[mysqld] # server\nport = 3306 # local port\n  max-connections=50 # tuned\nlog-error=\"/var/log/my#sql.log\"\n"
	options, err := parseConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if options["log_error"].value != "\"/var/log/my#sql.log\"" {
		t.Fatalf("quoted path changed: %+v", options)
	}
	got := editConfig(input, options, map[string]string{"port": "3308", "max_connections": ""})
	want := "# my.cnf\n[mysqld] # server\nport=3308 # local port\n  # tuned\nlog-error=\"/var/log/my#sql.log\"\n"
	if got != want {
		t.Fatalf("config = %q, want %q", got, want)
	}
	if _, err := parseConfig(input + "loose_max_connections=100\n"); err == nil {
		t.Fatal("option alias duplicated a setting")
	}
	if _, err := parseConfig(input + "!include /etc/my.cnf\n"); err == nil {
		t.Fatal("included option file could bypass managed settings")
	}
}

func TestMySQLTuningValue(t *testing.T) {
	for _, input := range []string{"32m", "4096", ""} {
		got, err := tuneValue(input, "size")
		if err != nil || got != strings.ToUpper(input) {
			t.Fatalf("size %q resulted in %q, %v", input, got, err)
		}
	}
	for _, input := range []string{"-1", "32M\nport=3307", "999999999999G"} {
		if _, err := tuneValue(input, "size"); err == nil {
			t.Errorf("accepted invalid size %q", input)
		}
	}
	if _, err := tuneValue("32M", "number"); err == nil {
		t.Fatal("allowed a size unit for a count")
	}
}
