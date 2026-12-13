package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginConfiguration(t *testing.T) {
	root := t.TempDir()
	data, err := json.Marshal(map[string]any{"Role":"legacy", "JobsRoot":root, "Executable":"mumax3", "Log":false, "Timeout":"2s"})
	if err != nil { t.Fatal(err) }
	got, err := parseOriginConfig(strings.NewReader(string(data)))
	if err != nil || got["jobs-root"] != root || got["exec"] != "mumax3" || got["log"] != "false" || got["timeout"] != "2s" {
		t.Fatal(got, err)
	}
	for _, raw := range []string{
		`{}`,
		`{"Role":"legacy","JobsRoot":"relative"}`,
		`{"Role":"legacy","Role":"protected-origin"}`,
		`{"Role":"legacy","jobsroot":"bad"}`,
		`{"Role":"protected-origin","JobsRoot":null}`,
		`{"Role":"legacy","Log":"false"}`,
		`{"Role":"legacy","Timeout":"0s"}`,
		`{"Role":"legacy"} {}`,
	} {
		if _, err := parseOriginConfig(strings.NewReader(raw)); err == nil { t.Fatal("accepted invalid configuration",raw) }
	}
	for _, role := range []string{"legacy", "protected-origin", "unknown"} {
		raw, _ := json.Marshal(map[string]any{"Role":role,"JobsRoot":root,"Database":filepath.Join(root,"state.db")})
		if _, err := parseOriginConfig(strings.NewReader(string(raw))); err == nil {t.Fatal("accepted incomplete or incompatible role", role)}
	}
	raw, _ := json.Marshal(map[string]any{"Role":"protected-origin","JobsRoot":root,"Database":filepath.Join(root,"state.db"),"Credentials":filepath.Join(root,"credentials.json"),"ListenOnly":true,"Listen":"127.0.0.1:8123","BulkTimeout":"30m"})
	got, err = parseOriginConfig(strings.NewReader(string(raw)))
	if err != nil || got["protected-origin"] == "" || got["protected-origin-bulk-timeout"]!="30m" {t.Fatal(got,err)}
}

func TestCanonicalJobsRoot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "jobs with spaces")
	if err := os.Mkdir(dir,0700); err != nil {t.Fatal(err)}
	got, err := canonicalJobsRoot(dir)
	want, e := filepath.EvalSymlinks(dir)
	if err != nil || e != nil || got != want {t.Fatal(got,err,want,e)}
	file := filepath.Join(dir,"input")
	if err := os.WriteFile(file,nil,0600); err != nil {t.Fatal(err)}
	for _, path := range []string{"", "relative", file, filepath.Join(dir,"missing")} {
		if _, err := canonicalJobsRoot(path); err == nil {t.Fatal("accepted invalid root",path)}
	}
}
