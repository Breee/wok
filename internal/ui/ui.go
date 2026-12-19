package ui

import (
	"fmt"
	"image/color"
	"io"
	"os"

	"golang.org/x/term"
)

func Action(out io.Writer, action, name string) {
	label := fmt.Sprintf("%-10s", action)
	if file, ok := out.(*os.File); ok && term.IsTerminal(int(file.Fd())) && os.Getenv("NO_COLOR") == "" {
		shade := color.RGBA{R: 80, G: 200, B: 150, A: 255}
		if action == "uninstall" {
			shade = color.RGBA{R: 255, G: 110, B: 110, A: 255}
		}
		label = fmt.Sprintf("\x1b[1;38;2;%d;%d;%dm%s\x1b[0m", shade.R, shade.G, shade.B, label)
	}
	fmt.Fprintf(out, "%s %s\n", label, name)
}
