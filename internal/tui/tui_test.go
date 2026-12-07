package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/UnitVectorY-Labs/gowebshot/internal/config"
)

func newTestModel() model {
	return newModel(config.DefaultConfig())
}

func TestEditInsertRespectsCursor(t *testing.T) {
	m := newTestModel()
	m.filename = "screen.png"
	m.editingField = fieldFilename
	m.setCursorForField(fieldFilename, 6)

	m.editInsert("-new")

	if got, want := m.filename, "screen-new.png"; got != want {
		t.Fatalf("expected filename %q, got %q", want, got)
	}
}

func TestSyncPresetFromDimensionsMatchesNamedPreset(t *testing.T) {
	m := newTestModel()
	m.customWidth = "1440"
	m.customHeight = "900"

	m.syncPresetFromDimensions()

	if got, want := m.currentPreset(), string(config.PresetDesktop); got != want {
		t.Fatalf("expected preset %q, got %q", want, got)
	}
}

func TestSyncPresetFromDimensionsFallsBackToCustom(t *testing.T) {
	m := newTestModel()
	m.customWidth = "1439"
	m.customHeight = "900"

	m.syncPresetFromDimensions()

	if got, want := m.currentPreset(), string(config.PresetCustom); got != want {
		t.Fatalf("expected preset %q, got %q", want, got)
	}
}

func TestAdjustEditingValueClampsNumericFields(t *testing.T) {
	m := newTestModel()

	m.editingField = fieldZoom
	m.zoomPercent = "1"
	m.adjustEditingValue(-1)
	if got := m.zoomPercent; got != "1" {
		t.Fatalf("expected zoom to clamp at 1, got %q", got)
	}

	m.editingField = fieldScroll
	m.scroll = "0"
	m.adjustEditingValue(-1)
	if got := m.scroll; got != "0" {
		t.Fatalf("expected scroll to clamp at 0, got %q", got)
	}

	m.editingField = fieldDelay
	m.delay = "0s"
	m.adjustEditingValue(-1)
	if got := m.delay; got != "0s" {
		t.Fatalf("expected delay to clamp at 0s, got %q", got)
	}

	m.editingField = fieldCropTop
	m.cropTop = "0"
	m.adjustEditingValue(-1)
	if got := m.cropTop; got != "0" {
		t.Fatalf("expected crop top to clamp at 0, got %q", got)
	}
}

func TestBuildConfigConvertsZoomPercentAndDelay(t *testing.T) {
	m := newTestModel()
	m.url = "https://example.com"
	m.zoomPercent = "125"
	m.scroll = "12"
	m.delay = "1500ms"
	m.cropTop = "10"
	m.cropBottom = "20"
	m.cropLeft = "30"
	m.cropRight = "40"
	m.shift = true

	cfg, err := m.buildConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Zoom != 1.25 {
		t.Fatalf("expected zoom 1.25, got %v", cfg.Zoom)
	}
	if cfg.Scroll != 12 {
		t.Fatalf("expected scroll 12, got %d", cfg.Scroll)
	}
	if cfg.Delay != 1500*time.Millisecond {
		t.Fatalf("expected delay 1500ms, got %s", cfg.Delay)
	}
	if cfg.Crop != (config.Crop{Top: 10, Bottom: 20, Left: 30, Right: 40}) {
		t.Fatalf("unexpected crop: %+v", cfg.Crop)
	}
	if !cfg.Shift {
		t.Fatal("expected shift to be enabled")
	}
}

func TestNewModelPrefillsInteractiveValues(t *testing.T) {
	initial := config.Config{
		URL:        "https://example.com",
		Dir:        "shots",
		Filename:   "example.png",
		Preset:     config.PresetCustom,
		Width:      800,
		Height:     600,
		Zoom:       1.25,
		Scroll:     42,
		Crop:       config.Crop{Top: 10, Bottom: 20, Left: 30, Right: 40},
		Shift:      true,
		Delay:      1500 * time.Millisecond,
		ChromePath: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	}

	m := newModel(initial)

	if m.url != initial.URL {
		t.Fatalf("expected URL %q, got %q", initial.URL, m.url)
	}
	if m.dir != initial.Dir {
		t.Fatalf("expected dir %q, got %q", initial.Dir, m.dir)
	}
	if m.filename != initial.Filename {
		t.Fatalf("expected filename %q, got %q", initial.Filename, m.filename)
	}
	if m.currentPreset() != string(config.PresetCustom) {
		t.Fatalf("expected preset %q, got %q", config.PresetCustom, m.currentPreset())
	}
	if m.customWidth != "800" || m.customHeight != "600" {
		t.Fatalf("expected dimensions 800x600, got %sx%s", m.customWidth, m.customHeight)
	}
	if m.zoomPercent != "125" {
		t.Fatalf("expected zoom percent 125, got %q", m.zoomPercent)
	}
	if m.scroll != "42" {
		t.Fatalf("expected scroll 42, got %q", m.scroll)
	}
	if m.cropTop != "10" || m.cropBottom != "20" || m.cropLeft != "30" || m.cropRight != "40" {
		t.Fatalf("unexpected crop values %q %q %q %q", m.cropTop, m.cropBottom, m.cropLeft, m.cropRight)
	}
	if !m.shift {
		t.Fatal("expected shift to be enabled")
	}
	if m.delay != "1.5s" {
		t.Fatalf("expected delay 1.5s, got %q", m.delay)
	}
	if m.chromePath != initial.ChromePath {
		t.Fatalf("expected chrome path %q, got %q", initial.ChromePath, m.chromePath)
	}
}

func TestEscCancelsFieldEdit(t *testing.T) {
	m := newTestModel()
	m.url = "https://original.example"
	m.startEditing(fieldURL)
	m.editInsert("/extra")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	got := updated.(model)

	if got.isEditing() {
		t.Fatal("expected editing to stop on Esc")
	}
	if got.url != "https://original.example" {
		t.Fatalf("expected URL to revert to original, got %q", got.url)
	}
}

func TestEscCancelsPresetPicker(t *testing.T) {
	m := newTestModel()
	m.activeTab = 3
	m.fieldIndex = 0

	// Open preset picker.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(model)
	if !m.presetPicking {
		t.Fatal("expected preset picker to open")
	}

	// Move to next preset (desktop 1440x900).
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = updated.(model)
	if m.currentPreset() != string(config.PresetDesktop) {
		t.Fatalf("expected desktop preset, got %q", m.currentPreset())
	}

	// Press Esc to cancel and restore widescreen (1920x1080).
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(model)
	if m.presetPicking {
		t.Fatal("expected preset picker to close on Esc")
	}
	if m.currentPreset() != string(config.PresetWidescreen) {
		t.Fatalf("expected preset to revert to widescreen, got %q", m.currentPreset())
	}
	if m.customWidth != "1920" || m.customHeight != "1080" {
		t.Fatalf("expected dimensions to revert to 1920x1080, got %sx%s", m.customWidth, m.customHeight)
	}
}

func TestBuildConfigRejectsInvalidTextInputs(t *testing.T) {
	m := newTestModel()
	m.url = "https://example.com"
	m.delay = "2" // missing unit

	if _, err := m.buildConfig(); err == nil {
		t.Fatal("expected error for invalid delay")
	}

	m = newTestModel()
	m.url = "https://example.com"
	m.customWidth = "abc"
	if _, err := m.buildConfig(); err == nil {
		t.Fatal("expected error for non-numeric width")
	}
}

func TestTriggerCaptureRoutesValidationErrorsToCorrectField(t *testing.T) {
	// Invalid .png extension routes to Output -> Filename (tab 2, field 1).
	m := newTestModel()
	m.url = "https://example.com"
	m.filename = "shot.jpg"
	m.activeTab = 0
	updated, _ := m.triggerCapture()
	got := updated.(model)
	if got.activeTab != 2 || got.fieldIndex != 1 {
		t.Fatalf("expected extension error to focus tab 2 field 1, got tab %d field %d", got.activeTab, got.fieldIndex)
	}

	// Crop exceeding width routes to Settings -> Crop Top (tab 3, field 6), not Width.
	m = newTestModel()
	m.url = "https://example.com"
	m.customWidth = "100"
	m.cropLeft = "60"
	m.cropRight = "50"
	m.activeTab = 0
	updated, _ = m.triggerCapture()
	got = updated.(model)
	if got.activeTab != 3 || got.fieldIndex != 6 {
		t.Fatalf("expected crop bounds error to focus tab 3 field 6, got tab %d field %d", got.activeTab, got.fieldIndex)
	}

	// Shift without crop routes to Settings -> Shift (tab 3, field 10).
	m = newTestModel()
	m.url = "https://example.com"
	m.shift = true
	m.activeTab = 0
	updated, _ = m.triggerCapture()
	got = updated.(model)
	if got.activeTab != 3 || got.fieldIndex != 10 {
		t.Fatalf("expected shift error to focus tab 3 field 10, got tab %d field %d", got.activeTab, got.fieldIndex)
	}
}

func TestEditingCtrlShortcuts(t *testing.T) {
	m := newTestModel()
	m.url = "https://example.com"
	m.startEditing(fieldURL)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlA})
	m = updated.(model)
	if m.cursorForField(fieldURL) != 0 {
		t.Fatalf("expected cursor at 0 after Ctrl+A, got %d", m.cursorForField(fieldURL))
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
	m = updated.(model)
	if m.cursorForField(fieldURL) != len(m.url) {
		t.Fatalf("expected cursor at end after Ctrl+E, got %d", m.cursorForField(fieldURL))
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m = updated.(model)
	if m.url != "" {
		t.Fatalf("expected empty URL after Ctrl+U, got %q", m.url)
	}
}

func TestEscQuitPromptClearsOnNextKey(t *testing.T) {
	m := newTestModel()
	m.activeTab = 1
	m.fieldIndex = 0

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(model)
	if !m.escOnce || m.message != quitPromptMsg {
		t.Fatalf("expected quit prompt, got escOnce=%v msg=%q", m.escOnce, m.message)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = updated.(model)
	if m.escOnce || m.message != "" {
		t.Fatalf("expected quit prompt to clear, got escOnce=%v msg=%q", m.escOnce, m.message)
	}
}

func TestViewFitsStandard80x24Terminal(t *testing.T) {
	m := newTestModel()
	m.width = 80
	m.height = 24
	m.message = "Screenshot saved to screenshot.png (120.0 KB)"

	for tab := range m.tabs {
		m.activeTab = tab
		view := m.View()
		if strings.Contains(view, "Terminal too small") {
			t.Fatalf("tab %d unexpectedly rendered too-small warning at 80x24", tab)
		}
		lines := strings.Count(view, "\n") + 1
		if lines > 24 {
			t.Fatalf("tab %d overflowed 80x24 terminal: rendered %d lines", tab, lines)
		}
	}
}

func TestOutputSizeSummary(t *testing.T) {
	m := newTestModel()
	m.url = "https://example.com"
	if got := m.outputSizeSummary(); got != "1920 × 1080 px" {
		t.Fatalf("unexpected default summary: %q", got)
	}

	m.cropTop = "120"
	if got := m.outputSizeSummary(); got != "1920 × 960 px (cropped from 1920 × 1080)" {
		t.Fatalf("unexpected cropped summary: %q", got)
	}

	m.shift = true
	if got := m.outputSizeSummary(); got != "1920 × 1080 px (captured at 1920 × 1200)" {
		t.Fatalf("unexpected shifted summary: %q", got)
	}
}
