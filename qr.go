package main

import (
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// primaryIP picks the address most likely to be the home or office LAN.
func primaryIP(ips []string) string {
	for _, prefix := range []string{"192.168.", "10."} {
		for _, ip := range ips {
			if strings.HasPrefix(ip, prefix) {
				return ip
			}
		}
	}
	if len(ips) > 0 {
		return ips[0]
	}
	return ""
}

func qrText(link string, reverseVideo bool) string {
	q, err := qrcode.New(link, qrcode.Medium)
	if err != nil {
		return ""
	}
	return renderQR(q.Bitmap(), reverseVideo)
}

func renderQR(bitmap [][]bool, reverseVideo bool) string {
	if len(bitmap) == 0 || len(bitmap[0]) == 0 {
		return ""
	}
	minX, minY := len(bitmap[0]), len(bitmap)
	maxX, maxY := -1, -1
	for y, row := range bitmap {
		for x, dark := range row {
			if dark {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < minX || maxY < minY {
		return ""
	}

	const quietZone = 4
	width, height := maxX-minX+1, maxY-minY+1
	canvasWidth, canvasHeight := width+quietZone*2, height+quietZone*2
	renderHeight := canvasHeight + canvasHeight%2
	dark := func(x, y int) bool {
		if x < quietZone || x >= canvasWidth-quietZone || y < quietZone || y >= canvasHeight-quietZone || y >= canvasHeight {
			return false
		}
		return bitmap[minY+y-quietZone][minX+x-quietZone]
	}
	var result strings.Builder
	for y := 0; y < renderHeight; y += 2 {
		if result.Len() > 0 {
			result.WriteByte('\n')
		}
		for x := 0; x < canvasWidth; x++ {
			top, bottom := dark(x, y), dark(x, y+1)
			if !reverseVideo {
				top, bottom = !top, !bottom
			}
			switch {
			case top && bottom:
				result.WriteRune('█')
			case top:
				result.WriteRune('▀')
			case bottom:
				result.WriteRune('▄')
			default:
				result.WriteByte(' ')
			}
		}
	}
	return result.String()
}
