package main

import (
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func TestEffectiveWorkerMode(t *testing.T) {
	coord := &gpucontrol.CoordinationOptions{}
	for _, tc := range []struct {
		name, mode, want string
		coord *gpucontrol.CoordinationOptions
		init bool
	}{
		{"new standalone", "standalone", "standalone", nil, true},
		{"existing standalone", "standalone", "standalone", nil, false},
		{"legacy unmanaged", "", "standalone", nil, false},
		{"legacy fresh initialization", "", "", nil, true},
		{"new managed", "managed", "managed", coord, true},
		{"managed without enrollment", "managed", "", nil, false},
		{"standalone with enrollment", "standalone", "", coord, false},
		{"implicit managed", "", "", coord, false},
		{"unknown mode", "automatic", "", nil, false},
	}{
		t.Run(tc.name, func(t *testing.T) {
			got, err := effectiveWorkerMode(workerSettings{Mode:tc.mode, Coordination:tc.coord}, tc.init)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("mode=%q error=%v want=%q", got, err, tc.want)
			}
		})
	}
}
