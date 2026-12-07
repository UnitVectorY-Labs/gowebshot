package cli

import (
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/UnitVectorY-Labs/gowebshot/internal/config"
)

func TestEmptyArgs_InteractiveMode(t *testing.T) {
	cfg, interactive, showVersion, err := ParseFlags([]string{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if !interactive {
		t.Fatal("expected interactive mode for empty args")
	}
	if cfg.Width != 1920 || cfg.Height != 1080 {
		t.Fatalf("expected default dimensions 1920x1080, got %dx%d", cfg.Width, cfg.Height)
	}
}

func TestURLFlagEnablesNonInteractiveMode(t *testing.T) {
	cfg, interactive, showVersion, err := ParseFlags([]string{"--url", "https://example.com"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if interactive {
		t.Fatal("expected non-interactive mode")
	}
	if cfg.URL != "https://example.com" {
		t.Fatalf("expected URL https://example.com, got %s", cfg.URL)
	}
}

func TestFlagsWithoutURLRemainInteractive(t *testing.T) {
	cfg, interactive, showVersion, err := ParseFlags([]string{"--preset", "square", "--delay", "1500ms"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if !interactive {
		t.Fatal("expected interactive mode when --url is omitted")
	}
	if cfg.Preset != "square" {
		t.Fatalf("expected preset square, got %s", cfg.Preset)
	}
	if cfg.Width != 1200 || cfg.Height != 1200 {
		t.Fatalf("expected 1200x1200 for square preset, got %dx%d", cfg.Width, cfg.Height)
	}
	if cfg.Delay != 1500*time.Millisecond {
		t.Fatalf("expected 1500ms delay, got %s", cfg.Delay)
	}
}

func TestPresetSquare(t *testing.T) {
	cfg, _, showVersion, err := ParseFlags([]string{"--preset", "square"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if cfg.Width != 1200 || cfg.Height != 1200 {
		t.Fatalf("expected 1200x1200 for square preset, got %dx%d", cfg.Width, cfg.Height)
	}
}

func TestPresetWithWidthErrors(t *testing.T) {
	_, _, _, err := ParseFlags([]string{"--preset", "square", "--width", "800"})
	if err == nil {
		t.Fatal("expected error when using --preset with --width")
	}
	expected := "cannot use --preset with --width/--height"
	if err.Error() != expected {
		t.Fatalf("expected error %q, got %q", expected, err.Error())
	}
}

func TestWidthWithoutHeightErrors(t *testing.T) {
	_, _, _, err := ParseFlags([]string{"--width", "800"})
	if err == nil {
		t.Fatal("expected error when using --width without --height")
	}
	expected := "--width and --height must be used together"
	if err.Error() != expected {
		t.Fatalf("expected error %q, got %q", expected, err.Error())
	}
}

func TestHelpReturnsErrHelp(t *testing.T) {
	_, _, _, err := ParseFlags([]string{"-h"})
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("expected flag.ErrHelp, got %v", err)
	}
}

func TestDelayFlag(t *testing.T) {
	cfg, interactive, showVersion, err := ParseFlags([]string{"--url", "https://example.com", "--delay", "1500ms"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if interactive {
		t.Fatal("expected non-interactive mode")
	}
	if cfg.Delay != 1500*time.Millisecond {
		t.Fatalf("expected 1500ms delay, got %s", cfg.Delay)
	}
}

func TestExplicitURLFlagKeepsNonInteractiveModeEvenWhenEmpty(t *testing.T) {
	_, interactive, showVersion, err := ParseFlags([]string{"--url", ""})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if interactive {
		t.Fatal("expected non-interactive mode when --url is provided")
	}
}

func TestCropAndShiftFlags(t *testing.T) {
	cfg, interactive, showVersion, err := ParseFlags([]string{
		"--url", "https://example.com",
		"--crop", "10,20,30,40",
		"--shift",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if showVersion {
		t.Fatal("expected showVersion to be false")
	}
	if interactive {
		t.Fatal("expected non-interactive mode")
	}
	if cfg.Crop != (config.Crop{Top: 10, Bottom: 20, Left: 30, Right: 40}) {
		t.Fatalf("unexpected crop: %+v", cfg.Crop)
	}
	if !cfg.Shift {
		t.Fatal("expected shift to be enabled")
	}
}

func TestCropFlagValidation(t *testing.T) {
	_, _, _, err := ParseFlags([]string{"--url", "https://example.com", "--crop", "10,20,30"})
	if err == nil {
		t.Fatal("expected crop parsing error")
	}
	if err.Error() != "crop must be in top,bottom,left,right format" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVersionFlagReturnsShowVersion(t *testing.T) {
	_, interactive, showVersion, err := ParseFlags([]string{"--version"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if interactive {
		t.Fatal("expected interactive mode to be false when showing version")
	}
	if !showVersion {
		t.Fatal("expected showVersion to be true")
	}
}

func TestUnexpectedPositionalArgsError(t *testing.T) {
	_, _, _, err := ParseFlags([]string{"https://example.com"})
	if err == nil {
		t.Fatal("expected error for positional argument")
	}
	if !strings.Contains(err.Error(), "--url") {
		t.Fatalf("expected helpful --url hint, got %v", err)
	}
}

func TestExplicitZeroDimensionsAreDetected(t *testing.T) {
	cfg, _, _, err := ParseFlags([]string{"--url", "https://example.com", "--width", "0", "--height", "600"})
	if err != nil {
		t.Fatalf("expected ParseFlags to accept explicit zero width for Validate() to reject, got %v", err)
	}
	if cfg.Width != 0 || cfg.Height != 600 {
		t.Fatalf("expected 0x600, got %dx%d", cfg.Width, cfg.Height)
	}
	if err := cfg.Validate(); err == nil || err.Error() != "width must be greater than 0" {
		t.Fatalf("expected width validation error, got %v", err)
	}

	_, _, _, err = ParseFlags([]string{"--preset", "square", "--width", "0"})
	if err == nil || err.Error() != "cannot use --preset with --width/--height" {
		t.Fatalf("expected preset/width conflict error, got %v", err)
	}
}
