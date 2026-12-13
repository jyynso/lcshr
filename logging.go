package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// statusRecorder remembers the status code and the number of bytes written.
type statusRecorder struct {
	http.ResponseWriter
	code        int
	bytes       int64
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(c int) {
	if !s.wroteHeader {
		s.code = c
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(c)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.wroteHeader = true
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the fast file-sending path (sendfile) working for large videos.
func (s *statusRecorder) ReadFrom(r io.Reader) (int64, error) {
	s.wroteHeader = true
	n, err := io.Copy(s.ResponseWriter, r)
	s.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func logged(next http.Handler, verbose, colors bool, requests *atomic.Int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		if !verbose && internalRequest(r.URL.Path) {
			return
		}
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		size := fmt.Sprintf("%d B", rec.bytes)
		sizeColor := "dim"
		if rec.code == http.StatusPartialContent {
			size = "stream"
			sizeColor = "amber"
		}
		statusColor := "dim"
		switch {
		case rec.code == http.StatusOK:
			statusColor = "green"
		case rec.code == http.StatusPartialContent:
			statusColor = "amber"
		case rec.code >= 400:
			statusColor = "red"
		}
		fmt.Fprintf(os.Stderr, "  %s  %s  %s  %s  %s  %s\n",
			style("dim", started.Format("15:04:05"), colors),
			style(statusColor, fmt.Sprintf("%03d", rec.code), colors),
			fmt.Sprintf("%-7s", r.Method),
			style("amber", fmt.Sprintf("%-30s", r.URL.RequestURI()), colors),
			style("dim", fmt.Sprintf("%-15s", ip), colors),
			style(sizeColor, size, colors),
		)
	})
}

func internalRequest(path string) bool {
	return strings.HasPrefix(path, "/_assets/") ||
		strings.HasPrefix(path, "/thumb/") ||
		path == "/favicon.ico" ||
		strings.HasPrefix(path, "/__lcshr/assets/") ||
		strings.HasPrefix(path, "/__lcshr/thumbs/")
}
