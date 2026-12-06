package main

import (
	"fmt"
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

// printQR draws the QR code in the terminal with half-height block characters.
// It uses fmt, not log, so the lines do not get a timestamp prefix.
func printQR(link string) {
	q, err := qrcode.New(link, qrcode.Medium)
	if err != nil {
		return
	}
	fmt.Println()
	fmt.Print(q.ToSmallString(false))
	fmt.Println()
}
