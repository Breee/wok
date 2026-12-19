package main

import (
	"fmt"
	"os"
	"runtime/debug"
	"strings"

	"github.com/Breee/wok/internal/cli"
)

var version = "dev"

func versionString() string {
	if version != "dev" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	result := strings.TrimPrefix(info.Main.Version, "v")
	if result == "" || result == "(devel)" {
		return version
	}
	if info.Main.Sum != "" {
		result += " (" + info.Main.Sum + ")"
	}
	return result
}

func main() {
	root := cli.New()
	root.Version = versionString()
	root.SetVersionTemplate("wok {{.Version}}\n")
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
