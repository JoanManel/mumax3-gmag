// Package gpubinding plans single-GPU child environments. It does not discover
// hardware, grant resources or launch the production simulator.
package gpubinding

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
)

var fullUUID = regexp.MustCompile("^GPU-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

type Binding struct {
	UUID string
	Slot int
}

func uuidSet(ids []string) (map[string]bool, error) {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !fullUUID.MatchString(id) || m[id] {
			return nil, fmt.Errorf("invalid or duplicate GPU UUID %q", id)
		}
		m[id] = true
	}
	return m, nil
}

// ParseInventory accepts successful nvidia-smi UUID-only output, not its index
// order. Callers must separately check the command's exit status.
func ParseInventory(output string) ([]string, error) {
	if strings.TrimSpace(output) == "" {
		return nil, nil
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	if _, err := uuidSet(lines); err != nil {
		return nil, err
	}
	return lines, nil
}

// Plan preserves configured slots, never inventory row order. A configured
// device missing from the observed inventory or hidden by the parent mask
// prevents admission rather than silently broadening visibility.
func Plan(configured, observed []string, mask string, maskSet bool) ([]Binding, error) {
	if _, err := uuidSet(configured); err != nil {
		return nil, err
	}
	present, err := uuidSet(observed)
	if err != nil {
		return nil, err
	}
	var permitted map[string]bool
	if maskSet {
		ids := []string(nil)
		if mask != "" {
			ids = strings.Split(mask, ",")
		}
		permitted, err = uuidSet(ids)
		if err != nil {
			return nil, err
		}
		for id := range permitted {
			if !present[id] {
				return nil, fmt.Errorf("parent mask UUID not observed: %s", id)
			}
		}
	}
	out := make([]Binding, 0, len(configured))
	for slot, id := range configured {
		if !present[id] {
			return nil, fmt.Errorf("configured GPU not observed: %s", id)
		}
		if maskSet && !permitted[id] {
			return nil, fmt.Errorf("configured GPU hidden by parent mask: %s", id)
		}
		out = append(out, Binding{UUID: id, Slot: slot})
	}
	return out, nil
}

// ChildEnv rechecks the supplied parent environment, then replaces its mask.
// A child must use -gpu=0. Slot is deliberately not a CUDA ordinal.
func (b Binding) ChildEnv(parent []string) ([]string, error) {
	if !fullUUID.MatchString(b.UUID) || b.Slot < 0 {
		return nil, fmt.Errorf("invalid GPU binding")
	}
	out := make([]string, 0, len(parent)+1)
	found := false
	for _, entry := range parent {
		key, value, ok := strings.Cut(entry, "=")
		isMask := key == "CUDA_VISIBLE_DEVICES" || (runtime.GOOS == "windows" && strings.EqualFold(key, "CUDA_VISIBLE_DEVICES"))
		if !ok || !isMask {
			out = append(out, entry)
			continue
		}
		if found {
			return nil, fmt.Errorf("duplicate parent CUDA mask")
		}
		found = true
		ids := []string(nil)
		if value != "" {
			ids = strings.Split(value, ",")
		}
		allowed, err := uuidSet(ids)
		if err != nil || !allowed[b.UUID] {
			return nil, fmt.Errorf("invalid or restrictive parent CUDA mask")
		}
	}
	return append(out, "CUDA_VISIBLE_DEVICES="+b.UUID), nil
}
