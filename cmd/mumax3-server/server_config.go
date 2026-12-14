package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	jobsRoot = flag.String("jobs-root", "", "Absolute root of user simulation directories; defaults to startup working directory")
	serverConfig = flag.String("server-config", "", "Absolute external JSON configuration for legacy or protected origin startup")
)

// The origin configuration maps to existing flags. The controlled worker has
// its own configuration because it consumes remote jobs, not a local queue.
type originField struct {
	flagName string
	kind string
	protected bool
}

var originFields = map[string]originField{
	"JobsRoot": {"jobs-root", "path", false},
	"Executable": {"exec", "executable", false},
	"Cache": {"cache", "path", false},
	"Listen": {"l", "string", false},
	"Scan": {"scan", "string", false},
	"Ports": {"ports", "string", false},
	"Timeout": {"timeout", "duration", false},
	"HalfLife": {"halflife", "duration", false},
	"Log": {"log", "bool", false},
	"ListenOnly": {"listen-only", "bool", false},
	"Database": {"protected-origin", "path", true},
	"Credentials": {"protected-origin-credentials", "path", true},
	"Certificate": {"protected-origin-cert", "path", true},
	"Key": {"protected-origin-key", "path", true},
	"IOTimeout": {"protected-origin-io-timeout", "duration", true},
 "BulkTimeout": {"protected-origin-bulk-timeout", "duration", true},
 "TrustedDashboardClients": {"trusted-dashboard-clients", "string", true},
 "SimulationGUIWorkers": {"simulation-gui-workers", "string", true},
 "DashboardJobActions": {"dashboard-job-actions", "bool", true},
}

func absoluteOrCommand(path string) bool {
	return path != "" && (filepath.IsAbs(path) ||
		(filepath.VolumeName(path) == "" && path != "." && path != ".." && !strings.ContainsAny(path, "/\\")))
}

// Exact field names, scalar types and no duplicate keys or nulls. In
// particular, an invalid protected configuration cannot fall back to legacy.
func parseOriginConfig(r io.Reader) (map[string]string, error) {
	d := json.NewDecoder(r)
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return nil, errors.New("invalid server configuration object")
	}
	values := map[string]string{}
	seen := map[string]bool{}
	role := ""
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, errors.New("invalid server configuration field")
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return nil, errors.New("duplicate or invalid server configuration field")
		}
		seen[key] = true
		var raw any
		if err := d.Decode(&raw); err != nil {
			return nil, errors.New("invalid server configuration value")
		}
		if key == "Role" {
			role, ok = raw.(string)
			if !ok {
				return nil, errors.New("invalid server Role")
			}
			continue
		}
		field, ok := originFields[key]
		if !ok {
			return nil, errors.New("unknown server configuration field")
		}
		if field.kind == "bool" {
			v, ok := raw.(bool)
			if !ok {
				return nil, fmt.Errorf("invalid %s", key)
			}
			values[field.flagName] = fmt.Sprint(v)
			continue
		}
		s, ok := raw.(string)
		if !ok || s == "" || strings.TrimSpace(s) != s {
			return nil, fmt.Errorf("invalid %s", key)
		}
		switch field.kind {
		case "path":
			if !filepath.IsAbs(s) {
				return nil, fmt.Errorf("%s must be absolute", key)
			}
		case "executable":
			if !absoluteOrCommand(s) {
				return nil, errors.New("Executable requires an absolute path or a PATH command")
			}
		case "duration":
			v, err := time.ParseDuration(s)
			if err != nil || v <= 0 {
				return nil, fmt.Errorf("invalid %s duration", key)
			}
		}
		values[field.flagName] = s
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid or trailing server configuration data")
	}
	if values["jobs-root"] == "" {
		return nil, errors.New("JobsRoot is required in server configuration")
	}
	switch role {
	case "legacy":
		for key, field := range originFields {
			if field.protected && seen[key] {
				return nil, errors.New("legacy role rejects protected origin settings")
			}
		}
	case "protected-origin":
		if values["protected-origin"] == "" || values["protected-origin-credentials"] == "" ||
			values["listen-only"] != "true" || values["l"] == "" {
			return nil, errors.New("protected origin requires Database, Credentials, Listen and ListenOnly")
		}
		if seen["Certificate"] != seen["Key"] {
			return nil, errors.New("complete origin TLS key pair required")
		}
	default:
		return nil, errors.New("Role must be legacy or protected-origin")
	}
	return values, nil
}

func canonicalJobsRoot(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("JobsRoot must be absolute")
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || filepath.Dir(root) == root {
		return "", errors.New("JobsRoot must be an existing non-volume-root directory")
	}
	return root, nil
}

func readOriginConfig(path string) (map[string]string, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("absolute server configuration path required")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 {
		return nil, errors.New("invalid server configuration file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(data) > 65536 {
		return nil, errors.New("server configuration unreadable or oversized")
	}
	return parseOriginConfig(strings.NewReader(string(data)))
}

// Run once, before the queue/root lock and before any listeners/goroutines.
// Changing process cwd here preserves the upstream relative HTTP/job paths
// and keeps protected ledger, publication and native queue on the same root.
func configureOriginStartup() error {
	// Distinguish an absent option from an explicitly empty path. A typo or
	// empty service variable must never open the historical default queue.
	var emptyPath bool
	flag.Visit(func(f *flag.Flag) {
		if (f.Name == "server-config" || f.Name == "jobs-root") && f.Value.String() == "" {
			emptyPath = true
		}
	})
	if emptyPath {
		return errors.New("explicit server configuration and jobs-root paths cannot be empty")
	}
	if *serverConfig != "" {
		var conflict bool
		flag.Visit(func(f *flag.Flag) {
			if f.Name != "server-config" && f.Name != "protected-origin-init" {
				conflict = true
			}
		})
		if conflict {
			return errors.New("server-config cannot be combined with other options except protected-origin-init")
		}
		values, err := readOriginConfig(*serverConfig)
		if err != nil {
			return err
		}
		if *protectedInit && values["protected-origin"] == "" {
			return errors.New("protected-origin-init requires protected-origin role")
		}
		for name, value := range values {
			if err := flag.Set(name, value); err != nil {
				return fmt.Errorf("invalid server configuration option %s", name)
			}
		}
	}
	if *jobsRoot == "" {
		return nil // exact historical working-directory behavior
	}
	root, err := canonicalJobsRoot(*jobsRoot)
	if err != nil {
		return err
	}
	if !absoluteOrCommand(*flag_mumax) {
		return errors.New("explicit JobsRoot requires absolute executable path or PATH command")
	}
	if *flag_cachedir != "" && !filepath.IsAbs(*flag_cachedir) {
		return errors.New("explicit JobsRoot requires absolute cache path")
	}
	if *serverConfig != "" {
		if _, err := externalPath(root, *serverConfig); err != nil {
			return err
		}
	}
	return os.Chdir(root)
}
