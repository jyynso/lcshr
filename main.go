package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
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
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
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
	"size":   formatSize,
	"date":   func(t time.Time) string { return t.Format("2 Jan 2006") },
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
		if name == r.URL.Path || strings.Contains(name, `\`) || !strings.HasSuffix(name, ".jpg") {
			http.NotFound(w, r)
			return
		}
		for _, part := range strings.Split(name, "/") {
			if part == "" || part == "." || part == ".." {
				http.NotFound(w, r)
				return
			}
		}
		videoPath := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(name, ".jpg")))
		ext := strings.ToLower(filepath.Ext(videoPath))
		if !imageExts[ext] && !videoExts[ext] {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(videoPath); err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		thumbPath := filepath.Join(thumbDir, filepath.FromSlash(name))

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
	verbose := flag.Bool("verbose", false, "show internal asset and thumbnail requests")
	flag.BoolVar(verbose, "v", false, "show internal asset and thumbnail requests")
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

	colors := terminalColorsEnabled()
	ips := lanIPs()
	networkURL := "unavailable"
	if ip := primaryIP(ips); ip != "" {
		networkURL = "http://" + ip + ":" + *port
	}
	sharing := "unavailable"
	if count, size, err := sharingSummary(absDir, *showHidden); err != nil {
		log.Printf("cannot summarize shared directory: %v", err)
	} else {
		sharing = fmt.Sprintf("%d items · %s", count, formatSize(size))
	}
	localURL := "http://localhost:" + *port
	qr := ""
	if !*noQR && networkURL != "unavailable" {
		qr = qrText(networkURL, colors)
	}
	activityWidth := terminalWidth()
	if qr == "" {
		printStartupCard(absDir, networkURL, localURL, sharing, colors)
	} else if width, ok := printDashboard(absDir, networkURL, localURL, sharing, qr, activityWidth, colors); ok {
		activityWidth = width
	} else {
		printStartupCard(absDir, networkURL, localURL, sharing, colors)
		fmt.Println()
		printQR(qr, colors)
	}
	printActivityHeader(colors, activityWidth)

	addr := "0.0.0.0:" + *port

	var served atomic.Int64
	srv := &http.Server{
		Addr:              addr,
		Handler:           logged(mux, *verbose, colors, &served),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdownErr := make(chan error, 1)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr <- srv.Shutdown(sctx)
	}()
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	if err := <-shutdownErr; err != nil {
		log.Printf("Server shutdown failed: %v", err)
	}
	fmt.Fprintf(os.Stderr, "Stopped · served %d requests\n", served.Load())
}

func printStartupCard(dir, networkURL, localURL, sharing string, colors bool) {
	const labelWidth = 10
	header := "lcshr · local share"
	badge := "● live"
	rows := [][2]string{
		{"Directory", dir},
		{"Network", networkURL},
		{"Local", localURL},
		{"Sharing", sharing},
	}
	headerWidth := len([]rune(header)) + len([]rune(badge)) + 1
	width := headerWidth
	for _, row := range rows {
		if rowWidth := labelWidth + 2 + len([]rune(row[1])); rowWidth > width {
			width = rowWidth
		}
	}
	border := func(left, fill, right string) string {
		return left + strings.Repeat(fill, width+2) + right
	}
	fmt.Println(style("dim", border("┌", "─", "┐"), colors))
	fmt.Printf("%s %s%s%s %s\n",
		style("dim", "│", colors),
		style("amber", header, colors),
		strings.Repeat(" ", width-headerWidth+1),
		style("green", badge, colors),
		style("dim", "│", colors),
	)
	for _, row := range rows {
		label := fmt.Sprintf("%-*s", labelWidth, row[0])
		value := row[1]
		valueColor := ""
		if row[0] == "Network" {
			valueColor = "amber"
		} else if row[0] == "Local" {
			valueColor = "dim"
		}
		contentWidth := labelWidth + 2 + len([]rune(value))
		fmt.Printf("%s %s%s%s %s\n",
			style("dim", "│", colors),
			style("dim", label+": ", colors),
			style(valueColor, value, colors),
			strings.Repeat(" ", width-contentWidth),
			style("dim", "│", colors),
		)
	}
	fmt.Println(style("dim", border("└", "─", "┘"), colors))
	fmt.Println(style("dim", "Ctrl+C to stop · -v for verbose", colors))
}

type dashboardLine struct {
	prefix      string
	value       string
	prefixColor string
	valueColor  string
}

func (line dashboardLine) width() int {
	return len([]rune(line.prefix)) + len([]rune(line.value))
}

func (line dashboardLine) render(width int, colors bool) string {
	padding := width - line.width()
	if padding < 0 {
		padding = 0
	}
	return style(line.prefixColor, line.prefix, colors) +
		style(line.valueColor, line.value, colors) +
		strings.Repeat(" ", padding)
}

func printDashboard(dir, networkURL, localURL, sharing, qr string, terminalWidth int, colors bool) (int, bool) {
	const labelWidth = 11
	row := func(label, value, valueColor string) dashboardLine {
		return dashboardLine{
			prefix:      "  " + fmt.Sprintf("%-*s ", labelWidth, label),
			value:       value,
			prefixColor: "dim",
			valueColor:  valueColor,
		}
	}
	leftRows := []dashboardLine{
		{prefix: "  ", value: "lcshr · local share", valueColor: "amber"},
		row("Directory", dir, ""),
		row("Network", networkURL, "amber"),
		row("Local", localURL, "dim"),
		row("Sharing", sharing, ""),
		{value: "  Ctrl+C to stop · -v for verbose", valueColor: "dim"},
	}
	leftWidth := 0
	badge := "● live"
	for i, line := range leftRows {
		lineWidth := line.width()
		if i == 0 {
			lineWidth += len([]rune(badge)) + 1
		}
		if lineWidth > leftWidth {
			leftWidth = lineWidth
		}
	}
	leftWidth += 2

	qrLines := strings.Split(strings.TrimRight(qr, "\r\n"), "\n")
	qrWidth := 0
	for _, line := range qrLines {
		if width := len([]rune(line)); width > qrWidth {
			qrWidth = width
		}
	}
	gap := 2
	gridWidth := leftWidth + 2 + gap + qrWidth
	if terminalWidth < 88 || gridWidth > terminalWidth {
		return gridWidth, false
	}

	leftTop := "╭" + strings.Repeat("─", leftWidth) + "╮"
	leftDivider := "├" + strings.Repeat("─", leftWidth) + "┤"
	leftBottom := "╰" + strings.Repeat("─", leftWidth) + "╯"
	leftCard := []string{
		style("dim", leftTop, colors),
		style("dim", "│", colors) + renderDashboardHeader(leftRows[0], leftWidth, badge, colors) + style("dim", "│", colors),
		style("dim", leftDivider, colors),
	}
	details := leftRows[1 : len(leftRows)-1]
	bodyHeight := max(len(details), len(qrLines)-6)
	for i := 0; i < bodyHeight; i++ {
		leftLine := dashboardLine{}
		if i < len(details) {
			leftLine = details[i]
		}
		leftCard = append(leftCard, style("dim", "│", colors)+leftLine.render(leftWidth, colors)+style("dim", "│", colors))
	}
	leftCard = append(leftCard,
		style("dim", leftDivider, colors),
		style("dim", "│", colors)+leftRows[len(leftRows)-1].render(leftWidth, colors)+style("dim", "│", colors),
		style("dim", leftBottom, colors),
	)
	qrOffset := (len(leftCard) - len(qrLines)) / 2
	for i := range leftCard {
		line := leftCard[i] + strings.Repeat(" ", gap)
		qrRow := i - qrOffset
		if qrRow >= 0 && qrRow < len(qrLines) {
			line += renderQRLine(qrLines[qrRow], colors)
		} else {
			line += blankQRLine(qrWidth, colors)
		}
		fmt.Println(line)
	}
	return gridWidth, true
}

func renderDashboardHeader(line dashboardLine, width int, badge string, colors bool) string {
	gap := width - line.width() - len([]rune(badge)) - 2
	return style(line.prefixColor, line.prefix, colors) +
		style(line.valueColor, line.value, colors) +
		strings.Repeat(" ", gap) +
		style("green", badge, colors) +
		"  "
}

func renderQRLine(line string, colors bool) string {
	if colors {
		return "\x1b[7m" + line + "\x1b[27m"
	}
	return line
}

func blankQRLine(width int, colors bool) string {
	if colors {
		return renderQRLine(strings.Repeat(" ", width), true)
	}
	return strings.Repeat("█", width)
}

func printQR(qr string, colors bool) {
	for _, line := range strings.Split(qr, "\n") {
		fmt.Println(renderQRLine(line, colors))
	}
}

func printActivityHeader(colors bool, width int) {
	const label = "  Activity "
	line := label + strings.Repeat("─", max(0, width-len([]rune(label))))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, style("dim", line, colors))
}

func style(color, text string, enabled bool) string {
	if !enabled || color == "" {
		return text
	}
	code := map[string]string{"dim": "2", "amber": "33", "green": "32", "red": "31"}[color]
	if code == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func terminalColorsEnabled() bool {
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled {
		return false
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && enableANSI(os.Stdout)
}

func terminalWidth() int {
	info, err := os.Stdout.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return 80
	}
	if width, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && width > 0 {
		return width
	}
	return consoleWidth()
}

func sharingSummary(root string, showHidden bool) (int64, int64, error) {
	var count, size int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if !showHidden && hidden(filepath.ToSlash(relative)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			count++
			size += info.Size()
		}
		return nil
	})
	return count, size, err
}

func formatSize(size int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(size)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", size, units[unit])
	}
	return fmt.Sprintf("%.2f %s", value, units[unit])
}
