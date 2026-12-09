package nativephp

import "testing"

func TestTuningDirectivesRespectSectionBoundaries(t *testing.T) {
	ini := "[PHP]\nupload_max_filesize = 2M\n; upload_max_filesize = 500M\nupload_max_filesize = 8M\n[PATH=/srv/app]\nupload_max_filesize = 20M\n"
	values, positions, end := tuningDirectives(ini, "", limitKeys)
	if values["upload_max_filesize"] != "8M" || positions["upload_max_filesize"] != 3 || end != 4 {
		t.Fatalf("wrong global settings: %v %v %d", values, positions, end)
	}
	pool := "[global]\n[www]\npm = dynamic\npm.max_children = 12\n[other]\npm.max_children = 40\n"
	values, _, end = tuningDirectives(pool, "www", poolKeys)
	if values["pm.max_children"] != "12" || end != 4 {
		t.Fatalf("wrong pool settings: %v %d", values, end)
	}
}
