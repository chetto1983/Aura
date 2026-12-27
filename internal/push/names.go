package push

import "strings"

// product is a browser or a system, and the words in a User-Agent that give it away.
type product struct {
	name  string
	marks []string
}

// Most browsers also name the ones they are built on, and Android and iPhones another system: the
// first that matches is the one.
var (
	browsers = []product{
		{"Edge", []string{"Edg"}},
		{"Samsung Internet", []string{"SamsungBrowser"}},
		{"Opera", []string{"OPR", "OPT/"}},
		{"Firefox", []string{"Firefox", "FxiOS"}},
		{"Chrome", []string{"Chrome", "CriOS"}},
		{"Safari", []string{"Safari"}},
	}
	systems = []product{
		{"Android", []string{"Android"}},
		{"iPhone", []string{"iPhone"}},
		{"iPad", []string{"iPad"}},
		{"Windows", []string{"Windows"}},
		{"macOS", []string{"Macintosh"}},
		{"Linux", []string{"Linux"}},
	}
)

// deviceName is how the list calls a browser, "Chrome · Android", from its User-Agent. The part it
// does not know is left out.
func deviceName(userAgent string) string {
	browser, system := productIn(userAgent, browsers), productIn(userAgent, systems)
	if browser == "" || system == "" {
		return browser + system
	}
	return browser + " · " + system
}

func productIn(userAgent string, products []product) string {
	for _, p := range products {
		for _, mark := range p.marks {
			if strings.Contains(userAgent, mark) {
				return p.name
			}
		}
	}
	return ""
}
