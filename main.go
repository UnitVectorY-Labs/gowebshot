package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/UnitVectorY-Labs/gowebshot/internal/capture"
	"github.com/UnitVectorY-Labs/gowebshot/internal/cli"
	"github.com/UnitVectorY-Labs/gowebshot/internal/output"
	"github.com/UnitVectorY-Labs/gowebshot/internal/tui"
)

var Version = "dev" // This will be set by the build systems to the release version
var semverPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

func buildVersionOutput(projectName, version string) string {
	normalized := version
	if semverPattern.MatchString(normalized) && !strings.HasPrefix(normalized, "v") {
		normalized = "v" + normalized
	}
	return fmt.Sprintf(
		"%s version %s (%s, %s/%s)",
		projectName,
		normalized,
		runtime.Version(),
		runtime.GOOS,
		runtime.GOARCH,
	)
}

func main() {
	// Set the build version from the build info if not set by the build system
	if Version == "dev" || Version == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
				Version = bi.Main.Version
			}
		}
	}

	cfg, isInteractive, showVersion, err := cli.ParseFlags(os.Args[1:])
	if err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if showVersion {
		fmt.Println(buildVersionOutput("gowebshot", Version))
		return
	}

	if isInteractive {
		if err := tui.Run(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "Validation error: %v\n", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	data, err := capture.Capture(ctx, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Capture error: %v\n", err)
		os.Exit(1)
	}

	path, err := output.ResolvePath(cfg.Dir, cfg.Filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Output path error: %v\n", err)
		os.Exit(1)
	}

	if err := output.WriteFile(path, data); err != nil {
		fmt.Fprintf(os.Stderr, "Write error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Screenshot saved to %s\n", path)
}
