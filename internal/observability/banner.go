package observability

import (
	"fmt"
	"os"

	"github.com/common-nighthawk/go-figure"
)

// PrintBanner renders the startup banner, colourised only on a real terminal
func PrintBanner(version string) {
	// @info - "Proxy" in banner3-D, because the full name is ~125 columns wide
	if useColor() {
		figure.NewColorFigure("Proxy", "banner3-D", "cyan", true).Print()
	} else {
		figure.NewFigure("Proxy", "banner3-D", true).Print()
	}
	fmt.Printf("   HTTP caching reverse proxy · %s\n\n", version)
}

func useColor() bool {
	// @info - Piped or file output stays plain, but the banner still prints
	if _, off := os.LookupEnv("NO_COLOR"); off {
		return false
	}
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
