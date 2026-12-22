package main

import (
	"io"
	"log"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/skip2/go-qrcode"
)

const (
	ansiBlackOnWhite   = "\x1b[30;47m"
	ansiReset          = "\x1b[0m"
	ansiBold           = "\x1b[1m"
	ansiDim            = "\x1b[2m"
	ansiRed            = "\x1b[31m"
	ansiBoldRed        = "\x1b[1;31m"
	ansiBoldGreen      = "\x1b[1;32m"
	ansiBoldUnderGreen = "\x1b[1;4;32m"
	ansiYellow         = "\x1b[33m"
	osc8Open           = "\x1b]8;;"
	osc8Sep            = "\x1b\\"
	osc8Close          = "\x1b]8;;\x1b\\"
)

var lanIfacePrefixes = [...]string{"wlan", "en", "eth", "wl", "wi-fi", "ethernet"}

type consoleCapabilities struct {
	hyperlinks bool
	showQr     bool
	color      bool
	maxQrWidth int
}

func detectConsoleCapabilities(w io.Writer) consoleCapabilities {
	return consoleCapabilities{
		hyperlinks: supportsHyperlinks(w),
		showQr:     supportsAnsiQr(w),
		color:      supportsAnsiColor(w),
		maxQrWidth: terminalWidth(w),
	}
}

func isInteractiveTerminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return !strings.EqualFold(os.Getenv("TERM"), "dumb")
}

func supportsHyperlinks(w io.Writer) bool {
	if !isInteractiveTerminal(w) {
		return false
	}
	return runtime.GOOS != "windows" || hasWindowsAnsiEnv()
}

func supportsAnsiQr(w io.Writer) bool {
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	if file, ok := w.(*os.File); ok {
		if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
			return false
		}
	}
	return enableConsoleAnsi(w)
}

func hasWindowsAnsiEnv() bool {
	return os.Getenv("WT_SESSION") != "" ||
		os.Getenv("TERM_PROGRAM") != "" ||
		os.Getenv("TERM") != "" ||
		os.Getenv("ANSICON") != ""
}

func supportsAnsiColor(w io.Writer) bool {
	if !isInteractiveTerminal(w) || os.Getenv("NO_COLOR") != "" {
		return false
	}
	return enableConsoleAnsi(w)
}

func styleText(enabled bool, code, text string) string {
	if !enabled || code == "" || text == "" {
		return text
	}
	return code + text + ansiReset
}

func logError(text string) {
	log.Print(styleText(supportsAnsiColor(os.Stderr), ansiRed, text))
}

func logWarning(text string) {
	log.Print(styleText(supportsAnsiColor(os.Stderr), ansiYellow, text))
}

func formatConsoleLink(url string, hyperlinks bool) string {
	return formatStyledConsoleLink(url, hyperlinks, false, false)
}

func formatStyledConsoleLink(url string, hyperlinks, highlight, color bool) string {
	label := url
	if highlight && color {
		label = styleText(true, ansiBoldUnderGreen, url)
	}
	if !hyperlinks {
		return label
	}
	return osc8Open + url + osc8Sep + label + osc8Close
}

func selectQrUrl(o options, addresses hostInventory, httpPort string, consoleIps []net.IP) string {
	if httpPort == "" {
		return ""
	}
	host := selectRemoteHost(o, addresses, consoleIps)
	if host == "" {
		return ""
	}
	return "http://" + net.JoinHostPort(host, httpPort)
}

func selectRemoteHost(o options, addresses hostInventory, consoleIps []net.IP) string {
	if o.public {
		return ""
	}
	if addresses.mdnsHost != "" {
		return addresses.mdnsHost
	}
	if addresses.bonjour != "" {
		return addresses.bonjour
	}
	var candidates []net.IP
	for _, ip := range consoleIps {
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
			continue
		}
		if !slices.ContainsFunc(candidates, ip.Equal) {
			candidates = append(candidates, ip)
		}
	}
	if len(candidates) == 1 {
		return candidates[0].String()
	}
	if len(candidates) > 1 {
		var lanMatches []net.IP
		for _, ip := range candidates {
			if isLanInterface(addresses.interfaceNames[ip.String()]) {
				lanMatches = append(lanMatches, ip)
			}
		}
		if len(lanMatches) == 1 {
			return lanMatches[0].String()
		}
	}
	return ""
}

func isLanInterface(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range lanIfacePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func renderConsoleQr(url string) (string, int, error) {
	const quiet = 2
	qr, err := qrcode.New(url, qrcode.Low)
	if err != nil {
		return "", 0, err
	}
	qr.DisableBorder = true
	bitmap := qr.Bitmap()
	size := len(bitmap)
	total := size + quiet*2
	isBlack := func(row, col int) bool {
		row -= quiet
		col -= quiet
		if row < 0 || col < 0 || row >= size || col >= size {
			return false
		}
		return bitmap[row][col]
	}

	var out strings.Builder
	for row := 0; row < total; row += 2 {
		out.WriteString(ansiBlackOnWhite)
		for col := range total {
			top := isBlack(row, col)
			bottom := row+1 < total && isBlack(row+1, col)
			switch {
			case top && bottom:
				out.WriteRune('█')
			case top:
				out.WriteRune('▀')
			case bottom:
				out.WriteRune('▄')
			default:
				out.WriteByte(' ')
			}
		}
		out.WriteString(ansiReset)
		if row+2 < total {
			out.WriteByte('\n')
		}
	}
	return out.String(), total, nil
}
