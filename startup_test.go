package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharingSummaryIncludesVisibleNestedFiles(t *testing.T) {
	root := t.TempDir()
	for path, content := range map[string]string{
		"root.txt":        "abc",
		"nested/child":    "12345",
		".hidden/ignored": "x",
	} {
		fullPath := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullPath, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	count, size, err := sharingSummary(root, false)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || size != 8 {
		t.Fatalf("visible summary = %d files, %d bytes; want 2 files, 8 bytes", count, size)
	}

	count, size, err = sharingSummary(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 || size != 9 {
		t.Fatalf("hidden summary = %d files, %d bytes; want 3 files, 9 bytes", count, size)
	}
}

func TestFormatSize(t *testing.T) {
	if got := formatSize(0); got != "0 B" {
		t.Fatalf("formatSize(0) = %q, want %q", got, "0 B")
	}
	if got := formatSize(1536); got != "1.50 KB" {
		t.Fatalf("formatSize(1536) = %q, want %q", got, "1.50 KB")
	}
}

func TestPrintDashboardUsesWideTerminal(t *testing.T) {
	link := "http://192.168.1.10:8080"
	qr := qrText(link, false)
	if _, ok := printDashboard(".", link, "http://localhost:8080", "1 item · 1 B", qr, 87, false); ok {
		t.Fatal("printDashboard should fall back below 88 columns")
	}
	if _, ok := printDashboard(".", link, "http://localhost:8080", "1 item · 1 B", qr, 200, false); !ok {
		t.Fatal("printDashboard should render when the terminal is wide enough")
	}
	qr = qrText(link, true)
	if _, ok := printDashboard(".", link, "http://localhost:8080", "1 item · 1 B", qr, 200, true); !ok {
		t.Fatal("printDashboard should render with ANSI reverse video")
	}
}

func TestRenderQRAddsFourCellQuietZone(t *testing.T) {
	if got, want := renderQR([][]bool{{true}}, true), "         \n         \n    ▀    \n         \n         "; got != want {
		t.Fatalf("renderQR(color mode) = %q, want %q", got, want)
	}
	if got, want := renderQR([][]bool{{true}}, false), "█████████\n█████████\n████▄████\n█████████\n█████████"; got != want {
		t.Fatalf("renderQR(no color) = %q, want %q", got, want)
	}
}

func TestRenderQRLineHonorsNoColor(t *testing.T) {
	if got, want := renderQRLine("▄", false), "▄"; got != want {
		t.Fatalf("renderQRLine(no color) = %q, want %q", got, want)
	}
	if got, want := renderQRLine("▄", true), "\x1b[7m▄\x1b[27m"; got != want {
		t.Fatalf("renderQRLine(color) = %q, want %q", got, want)
	}
}
