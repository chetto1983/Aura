package push

import (
	"strings"
	"testing"
)

func TestDeviceName(t *testing.T) {
	const (
		android = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) "
		iphone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) "
		windows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) "
	)
	for agent, want := range map[string]string{
		android + "Chrome/159.0.0.0 Mobile Safari/537.36":                     "Chrome · Android",
		android + "SamsungBrowser/30.0 Chrome/146.0.0.0 Mobile Safari/537.36": "Samsung Internet · Android",
		android + "Chrome/159.0.0.0 Mobile Safari/537.36 EdgA/159.0.0.0":      "Edge · Android",
		iphone + "Version/26.0 Mobile/15E148 Safari/604.1":                    "Safari · iPhone",
		iphone + "CriOS/159.0.0.0 Mobile/15E148 Safari/604.1":                 "Chrome · iPhone",
		// Aura on an iPhone's home screen, the only place there that gets push, names no browser.
		iphone + "Mobile/15E148": "iPhone",
		"Mozilla/5.0 (iPad; CPU OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1": "Safari · iPad",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15":          "Safari · macOS",
		windows + "Chrome/159.0.0.0 Safari/537.36 Edg/159.0.0.0":                                                                         "Edge · Windows",
		windows + "Chrome/159.0.0.0 Safari/537.36 OPR/140.0.0.0":                                                                         "Opera · Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:160.0) Gecko/20100101 Firefox/160.0":                                                         "Firefox · Linux",
		"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36":                 "Chrome",
		"curl/8.14.1": "",
		"":            "",
		strings.Repeat("x", 2<<10) + "\xff\x00 Firefox/160.0": "Firefox",
	} {
		if got := deviceName(agent); got != want {
			t.Errorf("deviceName(%.200q) = %q, want %q", agent, got, want)
		}
	}
}
