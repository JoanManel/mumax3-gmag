package main

import (
	"encoding/json"
	"net/http"
)

type queueStatus struct {
	Queued int `json:"queued"`
	Running int `json:"running"`
	Completed int `json:"completed"`
	Failed int `json:"failed"`
	Unknown int `json:"unknown"`
}

// Counts jobs owned by this node, regardless of execution host.
// Read cached state only; never advance scheduler pointers or contact peers.
func queueSnapshot() queueStatus {
	RLock()
	defer RUnlock()
	var s queueStatus
	for _, u := range Users {
		for _, j := range u.Jobs {
			switch j.Status() {
			case "QUEUED":
				s.Queued++
			case "RUNNING":
				s.Running++
			case "FINISHED":
				s.Completed++
			case "FAILED", "CANCELLED":
				// Keep the five-field telemetry contract: cancelled is terminal non-success.
				s.Failed++
			default:
				s.Unknown++
			}
		}
	}
	return s
}

func queueStatusHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	s := queueSnapshot()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(s)
}
