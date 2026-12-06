package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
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

func hidden(p string) bool {
	for _, s := range strings.Split(p, "/") {
		if len(s) > 1 && s[0] == '.' && s != ".." {
			return true
		}
	}
	return false
}

func handler(root string, showHidden bool) http.HandlerFunc {
	static := http.FileServer(http.Dir(root))

	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.Contains(r.URL.Path, `\`) {
			http.NotFound(w, r)
			return
		}
		if !showHidden && hidden(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		reqPath := filepath.Join(root, filepath.Clean(r.URL.Path))
		info, err := os.Stat(reqPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info.IsDir() && !strings.HasSuffix(r.URL.Path, "/") {
			u := *r.URL
			u.Path += "/"
			http.Redirect(w, r, u.String(), http.StatusMovedPermanently)
			return
		}
		if !info.IsDir() {
			static.ServeHTTP(w, r)
			return
		}

		entries, err := os.ReadDir(reqPath)
		if err != nil {
			http.Error(w, "cannot read folder", 500)
			return
		}

		var files []FileEntry
		for _, e := range entries {
			if !showHidden && strings.HasPrefix(e.Name(), ".") {
				continue
			}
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
		switch sortBy {
		case "size":
			sort.Slice(files, func(i, j int) bool {
				return (files[i].Size > files[j].Size)
			})
		case "date":
			sort.Slice(files, func(i, j int) bool {
				return files[i].ModTime.After(files[j].ModTime)
			})
		default:
			sort.Slice(files, func(i, j int) bool {
				return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
			})
		}

		sort.SliceStable(files, func(i, j int) bool { return files[i].IsDir && !files[j].IsDir })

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

		title := filepath.Base(root)
		if title == `\` || title == "/" {
			title = root
		}
		tmpl.Execute(w, map[string]interface{}{
			"Title":       title,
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
		name := strings.TrimPrefix(r.URL.Path, "/__lcshr/thumbs/")
		videoPath := filepath.Join(root, strings.TrimSuffix(name, ".jpg"))
		thumbPath := filepath.Join(thumbDir, name)

		if _, err := os.Stat(thumbPath); os.IsNotExist(err) {
			os.MkdirAll(filepath.Dir(thumbPath), 0755)

			thumbSem <- struct{}{}
			defer func() { <-thumbSem }()

			args := []string{"-i", videoPath, "-frames:v", "1", "-vf", "scale=320:-1", "-y", thumbPath}
			if !imageExts[strings.ToLower(filepath.Ext(videoPath))] {
				args = append([]string{"-ss", "00:00:01"}, args...) // seek only for video
			}
			cmd := exec.Command("ffmpeg", args...)
			out, err := cmd.CombinedOutput()
			if err != nil {
				log.Printf("ffmpeg failed for %s: %v\n%s", videoPath, err, out)
				http.Error(w, "thumb generation failed", 500)
				return
			}
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeFile(w, r, thumbPath)
	}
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
	showHidden := flag.Bool("hidden", false, "show dotfiles and dot-folders")
	noQR := flag.Bool("noqr", false, "do not print a QR code for the network URL")
	flag.Parse()

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		log.Fatal(err)
	}
	if st, err := os.Stat(absDir); err != nil || !st.IsDir() {
		log.Fatalf("not a folder: %s", absDir)
	}
	assetsSub, err := fs.Sub(assetFS, "_assets")
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", handler(absDir, *showHidden))
	mux.Handle("/__lcshr/assets/", http.StripPrefix("/__lcshr/assets/", http.FileServer(http.FS(assetsSub))))
	mux.HandleFunc("/__lcshr/thumbs/", thumbHandler(absDir, filepath.Join(absDir, ".thumbs")))

	addr := "0.0.0.0:" + *port
	log.Printf("Serving %s", absDir)
	log.Printf("Local:   http://localhost:%s", *port)
	for _, ip := range lanIPs() {
		log.Printf("Network: http://%s:%s", ip, *port)
	}
	if !*noQR {
		if ip := primaryIP(lanIPs()); ip != "" {
			printQR("http://" + ip + ":" + *port)
		}
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           logged(mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
		close(done)
	}()
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	<-done
}
