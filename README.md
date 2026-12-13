# lcshr
A simple local LAN file server. Run in any folder and browse its contents from any device on the same network.

## Building and Running
Requires [Go](https://go.dev/dl/) installed.
```bash
git clone https://github.com/jyynso/lcshr.git
cd lcshr
go build -o lcshr.exe .
./lcshr.exe -dir "C:\path\to\folder" -port 8080
```
On Linux or macOS: `go build -o lcshr . && ./lcshr -dir /path/to/folder`
or run the exe on your chosen folder.

## Stack
- Go (`net/http`, `html/template`, `embed`)
- JS and CSS
- `ffmpeg` for video thumbnails
- [`skip2/go-qrcode`](https://github.com/skip2/go-qrcode) for the terminal QR code

In progress, built as a learning project.

## Flags
| Flag | Default | Meaning |
|---|---|---|
| `-dir` | `.` | Folder to serve |
| `-port` | `8080` | Port to listen on |
| `-hidden` | off | Show dotfiles and dot-folders (hidden by default) |
| `-noqr` | off | Do not print the QR code at startup |
| `-v`, `--verbose` | off | Show internal asset and thumbnail requests |

## Output
The server prints aligned request logs, suppressing internal asset and thumbnail requests unless `-v` or `--verbose` is set. At startup it displays the served directory and network URLs, plus a QR code for the network address so a phone on the same network can open the site. Use `-noqr` to turn the QR code off.

## Requirements
- Go (to build). The first build downloads one dependency (go-qrcode), so it needs internet access once.
- `ffmpeg` on your `PATH` for video thumbnails. Without it, everything else still works but video tiles stay blank.

## Security
The server listens on all network interfaces and has no login. Everyone on the same network can read everything in the served folder (except dotfiles, unless `-hidden` is set). Do not run it in your home folder, on a drive root, or on public Wi-Fi.