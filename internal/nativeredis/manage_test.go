package nativeredis

import (
	"strings"
	"testing"
)

func TestManagedRedisConfigurationKeepsIsolation(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	target := Prefix()
	old := configText(target, 6379) + "# 保留注释\nsave 300 10\nsave 60 1000\n"
	next := replaceSettings(old, map[string]string{"maxmemory": "64mb", "save": `""`})
	settings, err := validateSettings(next, target, 6379)
	if err != nil || settings["save"] != `""` || settings["maxmemory"] != "64mb" ||
		!strings.Contains(next, "# 保留注释") || strings.Count(next, "\nsave ") != 1 {
		t.Fatalf("updated configuration: %q (%v)", next, err)
	}
	for _, edits := range []map[string]string{
		{"bind": "0.0.0.0"},
		{"appendonly": "no", "save": `""`},
		{"include": "/tmp/other.conf"},
	} {
		if _, err := validateSettings(replaceSettings(old, edits), target, 6379); err == nil {
			t.Fatalf("accepted unsupported configuration: %+v", edits)
		}
	}
}

func TestRedisKeyPayloadFormats(t *testing.T) {
	commands := map[string]string{"string": "SET", "hash": "HSET", "list": "RPUSH", "set": "SADD", "zset": "ZADD"}
	payloads := map[string]string{"string": `""`, "hash": `{"a":"b"}`, "list": `["x"]`, "set": `["x"]`, "zset": `[{"member":"x","score":10}]`}
	for kind, payload := range payloads {
		cmd, err := createCommand(KeyChange{Name: "key", Type: kind, Value: []byte(payload)})
		if err != nil || len(cmd) < 3 || cmd[0] != commands[kind] || cmd[1] != "key" {
			t.Fatalf("type %s produced %v (%v)", kind, cmd, err)
		}
	}
	if _, err := createCommand(KeyChange{Type: "zset", Value: []byte(`[{"member":"x"}]`)}); err == nil {
		t.Fatal("accepted a sorted set member without a score")
	}
	if raw, err := keyText("AAE"); err != nil || raw != "\x00\x01" {
		t.Fatalf("binary key round trip = %q (%v)", raw, err)
	}
}
