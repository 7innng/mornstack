package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

func TestWindowStateSaveLoadAndFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "window-state.json")

	// Missing file falls back to defaults.
	if got := loadWindowStateFrom(path); got != defaultWindowState() {
		t.Fatalf("expected default state for missing file, got %+v", got)
	}

	// Valid save + reload round-trip.
	want := windowState{Width: 1680, Height: 980, X: 140, Y: 72, HasPos: true}
	if err := saveWindowStateTo(path, want); err != nil {
		t.Fatalf("saveWindowStateTo: %v", err)
	}
	if got := loadWindowStateFrom(path); got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}

	// Corrupt JSON falls back cleanly.
	if err := os.WriteFile(path, []byte("{bad json"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := loadWindowStateFrom(path); got != defaultWindowState() {
		t.Fatalf("expected default state for corrupt json, got %+v", got)
	}
}

func TestClampWindowToScreens(t *testing.T) {
	single := []runtime.Screen{{IsPrimary: true, Width: 1440, Height: 900}}
	// Window larger than single laptop display and positioned off-screen gets clamped safely.
	w, h, x, y, applyPos := clampWindowToScreens(windowState{
		Width: 2200, Height: 1200, X: 2500, Y: 1100, HasPos: true,
	}, single)
	if w != 1440 || h != 900 || !applyPos || x > 1440-240 || y > 900-120 {
		t.Fatalf("expected clamped window on single display, got w=%d h=%d x=%d y=%d apply=%v", w, h, x, y, applyPos)
	}

	// Maximised window keeps normal dimensions without overriding position.
	w2, h2, _, _, applyPos2 := clampWindowToScreens(windowState{
		Width: 1340, Height: 860, X: 50, Y: 50, HasPos: true, Maximised: true,
	}, single)
	if w2 != 1340 || h2 != 860 || applyPos2 {
		t.Fatalf("expected maximised state to skip position override, got w=%d h=%d apply=%v", w2, h2, applyPos2)
	}
}
