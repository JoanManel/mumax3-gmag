package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestQueueStatusHTTP(t *testing.T) {
	oldUsers, oldMode := Users, *flagGPUMode
	defer func() { Users = oldUsers; *flagGPUMode = oldMode }()
	u := &User{Jobs: []*Job{
		{ID: "local/user/queued.mx3"},
		{ID: "local/user/running.mx3", Output: "running.out/", Host: "remote:35360"},
		{ID: "local/user/done.mx3", Output: "done.out/", ExitStatus: "0"},
		{ID: "local/user/failed.mx3", Output: "failed.out/", ExitStatus: "1"},
		{ID: "local/user/exhausted.mx3", RequeCount: MaxRequeue},
		{ID: "local/user/cancelled.mx3", Output: "cancelled.out/", ExitStatus: cancelledExitStatus},
	}, nextPtr: 2}
	Users = map[string]*User{"a": u, "b": &User{Jobs: []*Job{{ID: "local/b/queued.mx3"}}}}
	want := queueStatus{Queued: 2, Running: 1, Completed: 2, Failed: 2, Unknown: 0}
	for _, mode := range []string{"standalone", "managed"} {
		*flagGPUMode = mode
		w := httptest.NewRecorder()
		queueStatusHTTP(w, httptest.NewRequest("GET", "http://localhost/queue/status", nil))
		var got queueStatus
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got != want {
			t.Fatalf("%s: %d %s", mode, w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" || u.nextPtr != 2 {
			t.Fatal("cached response or scheduler pointer changed")
		}
	}
	w := httptest.NewRecorder()
	queueStatusHTTP(w, httptest.NewRequest("POST", "http://localhost/queue/status", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "GET" { t.Fatal(w.Code) }
	Users = nil
	if got := queueSnapshot(); got != (queueStatus{}) { t.Fatal(got) }
}
