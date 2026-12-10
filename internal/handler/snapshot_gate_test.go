package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSnapshotWritesDisabledByDefault(t *testing.T) {
	t.Setenv("ENABLE_SNAPSHOT_WRITES", "")
	service := New("")
	cases := []struct {
		name string
		h    http.HandlerFunc
		path string
	}{
		{name: "erd", h: service.SaveERD, path: "/api/metadata/erd/save"},
		{name: "metadata", h: service.SaveMetadata, path: "/api/metadata/save"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, tc.path, nil)
			tc.h(recorder, request)
			if recorder.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
			}
		})
	}
}

func TestSnapshotWritesRequireExplicitOptIn(t *testing.T) {
	t.Setenv("ENABLE_SNAPSHOT_WRITES", "true")
	service := New("")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/metadata/save", nil)
	service.SaveMetadata(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d after opt-in with no database", recorder.Code, http.StatusServiceUnavailable)
	}
}
