package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type FileEntry struct {
	Name    string
	IsImage bool
	IsVideo bool
	IsDir   bool
	ModTime time.Time
	Size    int64
}

type Breadcrumb struct {
	Name string
	Path string
}

//go:embed tmplt.html
var tmpltHTML string

//go:embed _assets/style.css _assets/script.js
var assetFS embed.FS

var tmpl = template.Must(template.New("index").Funcs(template.FuncMap{
	"urlenc": url.PathEscape,
}).Parse(tmpltHTML))

var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

var videoExts = map[string]bool{
	".mp4": true, ".webm": true, ".mov": true, ".mkv": true,
}

var thumbSem = make(chan struct{}, 4)

func handler(root string) http.HandlerFunc {
	fs := http.FileServer(http.Dir(root))

	return func(w http.ResponseWriter, r *http.Request) {
		reqPath := filepath.Join(root, filepath.Clean(r.URL.Path))
		if info, err := os.Stat(reqPath); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}

		entries, err := os.ReadDir(reqPath)
		if err != nil {
			http.Error(w, "cannot read folder", 500)
			return
		}

		var files []FileEntry
		for _, e := range entries {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			info, err := e.Info()
			if err != nil {
				continue
			}
			files = append(files, FileEntry{
				Name:    e.Name(),
				IsImage: imageExts[ext],
				IsVideo: videoExts[ext],
				IsDir:   e.IsDir(),
				ModTime: info.ModTime(),
				Size:    info.Size(),
			})
		}

		sortBy := r.URL.Query().Get("sort")
		sort.SliceStable(files, func(i, j int) bool {
			a, b := files[i], files[j]
			if a.IsDir != b.IsDir {
				return a.IsDir
			}
			switch sortBy {
			case "size":
				if a.Size != b.Size {
					return a.Size > b.Size
				}
			case "date":
				if !a.ModTime.Equal(b.ModTime) {
					return a.ModTime.After(b.ModTime)
				}
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		})

		var lightboxItems []map[string]interface{}
		for _, f := range files {
			if f.IsImage || f.IsVideo {
				lightboxItems = append(lightboxItems, map[string]interface{}{
					"name":  f.Name,
					"video": f.IsVideo,
				})
			}
		}
		itemsJSON, _ := json.Marshal(lightboxItems)

		urlPath := strings.Trim(r.URL.Path, "/")
		var crumbs []Breadcrumb
		if urlPath != "" {
			parts := strings.Split(urlPath, "/")
			accum := ""
			for _, p := range parts {
				accum += "/" + p
				crumbs = append(crumbs, Breadcrumb{Name: p, Path: accum})
			}
		}

		tmpl.Execute(w, map[string]interface{}{
			"Title":       filepath.Base(root),
			"Files":       files,
			"Sort":        sortBy,
			"ItemsJSON":   template.JS(itemsJSON),
			"Breadcrumbs": crumbs,
			"CurrentPath": urlPath,
		})
	}
}

func thumbHandler(root, thumbDir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/thumbs/")
		src := strings.TrimSuffix(rel, ".jpg")
		if src == rel || strings.ContainsRune(rel, '\\') ||
			!videoExts[strings.ToLower(path.Ext(src))] {
			http.NotFound(w, r)
			return
		}
		// path.Clean on a rooted path can never climb above "/"
		videoPath := filepath.Join(root, filepath.FromSlash(path.Clean("/"+src)))
		thumbPath := filepath.Join(thumbDir, filepath.FromSlash(path.Clean("/"+rel)))

		if _, err := os.Stat(videoPath); err != nil {
			http.NotFound(w, r)
			return
		}
		if _, err := os.Stat(thumbPath); err != nil {
			select {
			case thumbSem <- struct{}{}:
				defer func() { <-thumbSem }()
			case <-r.Context().Done():
				return
			}
			if _, err := os.Stat(thumbPath); err != nil { // someone else finished it
				if err := makeThumb(r.Context(), videoPath, thumbPath); err != nil {
					log.Printf("thumb %s: %v", videoPath, err)
					http.Error(w, "thumb failed", http.StatusInternalServerError)
					return
				}
			}
		}
		http.ServeFile(w, r, thumbPath)
	}
}

func makeThumb(ctx context.Context, src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	tmp := dst + ".tmp.jpg" // ffmpeg infers format from the extension
	defer os.Remove(tmp)

	for _, ss := range []string{"1", "0"} { // 0 = fallback for clips under 1 s
		out, err := exec.CommandContext(ctx, "ffmpeg", "-ss", ss, "-i", src,
			"-frames:v", "1", "-vf", "scale=320:-1", "-y", tmp).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		if _, err := os.Stat(tmp); err == nil {
			return os.Rename(tmp, dst)
		}
	}
	return errors.New("ffmpeg produced no frame")
}

func lanIPs() []string {
	var ips []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() {
			if ip4 := ipn.IP.To4(); ip4 != nil {
				ips = append(ips, ip4.String())
			}
		}
	}
	return ips
}

func main() {
	dir := flag.String("dir", ".", "folder to serve")
	port := flag.String("port", "8080", "port to listen on")
	flag.Parse()

	absDir, _ := filepath.Abs(*dir)
	http.HandleFunc("/", handler(absDir))
	http.Handle("/_assets/", http.FileServer(http.FS(assetFS)))
	http.HandleFunc("/thumbs/", thumbHandler(absDir, filepath.Join(absDir, ".thumbs")))

	addr := "0.0.0.0:" + *port
	log.Printf("Serving %s", absDir)
	log.Printf("Local:   http://localhost:%s", *port)
	for _, ip := range lanIPs() {
		log.Printf("Network: http://%s:%s", ip, *port)
	}
	log.Fatal(http.ListenAndServe(addr, nil))
}
