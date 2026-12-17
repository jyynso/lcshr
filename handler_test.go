package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	gridNamePattern = regexp.MustCompile(`<span class="name">([^<]*)</span>`)
	itemsPattern    = regexp.MustCompile(`const items = (.*);`)
)

func writeTestFile(t *testing.T, path, content string, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if !modTime.IsZero() {
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
}

func gridNames(t *testing.T, body string) []string {
	t.Helper()
	matches := gridNamePattern.FindAllStringSubmatch(body, -1)
	names := make([]string, len(matches))
	for i, match := range matches {
		names[i] = match[1]
	}
	return names
}

func TestHandlerRejectsUnsupportedMethods(t *testing.T) {
	h := handler(t.TempDir(), false)
	tests := []struct {
		name   string
		method string
	}{
		{name: "POST", method: http.MethodPost},
		{name: "DELETE", method: http.MethodDelete},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
			}
		})
	}
}

func TestHandlerRejectsBackslashPaths(t *testing.T) {
	h := handler(t.TempDir(), false)
	tests := []struct {
		name string
		path string
	}{
		{name: "nested", path: `/folder\file.txt`},
		{name: "parent", path: `/..\secret.txt`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
			}
		})
	}
}

func TestHandlerRedirectsDirectoriesWithQuery(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	h := handler(root, false)
	tests := []struct {
		name     string
		path     string
		location string
	}{
		{name: "sort date", path: "/sub?sort=date", location: "/sub/?sort=date"},
		{name: "multiple params", path: "/sub?sort=size&view=grid", location: "/sub/?sort=size&view=grid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusMovedPermanently {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusMovedPermanently)
			}
			if got := rec.Header().Get("Location"); got != tt.location {
				t.Fatalf("Location = %q, want %q", got, tt.location)
			}
		})
	}
}

func TestHandlerHidesDotfilesByDefault(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".env"), "SECRET=1", time.Time{})
	writeTestFile(t, filepath.Join(root, ".secret", "inner.txt"), "hidden", time.Time{})
	writeTestFile(t, filepath.Join(root, "visible.txt"), "visible", time.Time{})

	tests := []struct {
		name       string
		showHidden bool
		path       string
		wantStatus int
		wantNames  []string
		wantBody   string
	}{
		{
			name:       "hidden by default",
			showHidden: false,
			path:       "/",
			wantStatus: http.StatusOK,
			wantNames:  []string{"visible.txt"},
		},
		{
			name:       "hidden file denied by default",
			showHidden: false,
			path:       "/.env",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "shown when enabled",
			showHidden: true,
			path:       "/",
			wantStatus: http.StatusOK,
			wantNames:  []string{".secret", ".env", "visible.txt"},
		},
		{
			name:       "hidden file served when enabled",
			showHidden: true,
			path:       "/.env",
			wantStatus: http.StatusOK,
			wantBody:   "SECRET=1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := handler(root, tt.showHidden)
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantBody != "" {
				if !strings.Contains(rec.Body.String(), tt.wantBody) {
					t.Fatalf("body %q does not contain %q", rec.Body.String(), tt.wantBody)
				}
				return
			}
			if tt.wantNames != nil {
				if got := gridNames(t, rec.Body.String()); !slices.Equal(got, tt.wantNames) {
					t.Fatalf("listing = %v, want %v", got, tt.wantNames)
				}
			}
		})
	}
}

func TestHandlerSortsFoldersThenFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Zfolder"), 0755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "Zfolder"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "Bravo.txt"), "a", time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC))
	writeTestFile(t, filepath.Join(root, "alpha.txt"), "12345", time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC))
	writeTestFile(t, filepath.Join(root, "charlie.png"), "123", time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC))
	writeTestFile(t, filepath.Join(root, "delta.mp4"), "1234", time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))

	h := handler(root, false)
	tests := []struct {
		sort       string
		wantGrid   []string
		wantItems  []string
		wantVideos []bool
	}{
		{
			sort:       "name",
			wantGrid:   []string{"Zfolder", "alpha.txt", "Bravo.txt", "charlie.png", "delta.mp4"},
			wantItems:  []string{"charlie.png", "delta.mp4"},
			wantVideos: []bool{false, true},
		},
		{
			sort:       "date",
			wantGrid:   []string{"Zfolder", "alpha.txt", "charlie.png", "Bravo.txt", "delta.mp4"},
			wantItems:  []string{"charlie.png", "delta.mp4"},
			wantVideos: []bool{false, true},
		},
		{
			sort:       "size",
			wantGrid:   []string{"Zfolder", "alpha.txt", "delta.mp4", "charlie.png", "Bravo.txt"},
			wantItems:  []string{"delta.mp4", "charlie.png"},
			wantVideos: []bool{true, false},
		},
	}
	for _, tt := range tests {
		t.Run(tt.sort, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/?sort="+tt.sort, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			body := rec.Body.String()
			if got := gridNames(t, body); !slices.Equal(got, tt.wantGrid) {
				t.Fatalf("grid order = %v, want %v", got, tt.wantGrid)
			}

			match := itemsPattern.FindStringSubmatch(body)
			if match == nil {
				t.Fatal("items JSON not found in response")
			}
			var items []struct {
				Name  string `json:"name"`
				Video bool   `json:"video"`
			}
			if err := json.Unmarshal([]byte(match[1]), &items); err != nil {
				t.Fatalf("decode items JSON %q: %v", match[1], err)
			}
			gotNames := make([]string, len(items))
			gotVideos := make([]bool, len(items))
			for i, item := range items {
				gotNames[i] = item.Name
				gotVideos[i] = item.Video
			}
			if !slices.Equal(gotNames, tt.wantItems) || !slices.Equal(gotVideos, tt.wantVideos) {
				t.Fatalf("items = %v %v, want %v %v", gotNames, gotVideos, tt.wantItems, tt.wantVideos)
			}
		})
	}
}

func TestThumbHandlerRejectsInvalidRequests(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "clip.txt"), "text", time.Time{})
	writeTestFile(t, filepath.Join(root, "nested", "video.mp4"), "video", time.Time{})
	t.Setenv("PATH", t.TempDir())

	thumbDir := filepath.Join(root, ".thumbs")
	h := thumbHandler(root, thumbDir)
	tests := []struct {
		name string
		path string
	}{
		{name: "traversal", path: "/__lcshr/thumbs/../secret.mp4.jpg"},
		{name: "backslash", path: `/__lcshr/thumbs/nested\video.mp4.jpg`},
		{name: "non-media", path: "/__lcshr/thumbs/clip.txt.jpg"},
		{name: "missing source", path: "/__lcshr/thumbs/missing.mp4.jpg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusNotFound, rec.Body.String())
			}
		})
	}
	if entries, err := os.ReadDir(thumbDir); err == nil && len(entries) != 0 {
		t.Fatalf("thumbnails were generated for rejected requests: %v", entries)
	}
}
