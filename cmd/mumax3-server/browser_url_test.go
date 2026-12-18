package main

import "testing"

func TestBrowserFileURL(t *testing.T) {
	tests := []struct{ id, want string }{
		{"192.0.2.10:35360/user/file.mx3", "http://192.0.2.10:35360/fs/user/file.mx3"},
		{"192.0.2.10:35360/user\\file.mx3", "http://192.0.2.10:35360/fs/user/file.mx3"},
		{"192.0.2.10:35360/user\\file.out/", "http://192.0.2.10:35360/fs/user/file.out/"},
		{"192.0.2.10:35360/user\\file #1%.mx3", "http://192.0.2.10:35360/fs/user/file%20%231%25.mx3"},
		{"192.0.2.10:35360/user\\còpia.mx3", "http://192.0.2.10:35360/fs/user/c%C3%B2pia.mx3"},
	}
	for _, tc := range tests {
		if got := browserFileURL(tc.id); got != tc.want {
			t.Errorf("browserFileURL(%q) = %q; want %q", tc.id, got, tc.want)
		}
	}
}
