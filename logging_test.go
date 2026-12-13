package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInternalRequest(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/_assets/style.css", true},
		{"/thumb/video.jpg", true},
		{"/favicon.ico", true},
		{"/__lcshr/assets/style.css", true},
		{"/__lcshr/thumbs/video.jpg", true},
		{"/", false},
		{"/video.mp4", false},
	}
	for _, tt := range tests {
		if got := internalRequest(tt.path); got != tt.want {
			t.Errorf("internalRequest(%q) = %t, want %t", tt.path, got, tt.want)
		}
	}
}

func TestStatusRecorderTracksPartialResponse(t *testing.T) {
	w := httptest.NewRecorder()
	rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
	rec.WriteHeader(http.StatusPartialContent)
	rec.WriteHeader(http.StatusInternalServerError)
	if _, err := rec.Write([]byte("video")); err != nil {
		t.Fatal(err)
	}
	if rec.code != http.StatusPartialContent || rec.bytes != 5 {
		t.Fatalf("recorded status/bytes = %d/%d, want %d/5", rec.code, rec.bytes, http.StatusPartialContent)
	}
}
