package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/7innng/mornstack/internal/store"
)

const (
	defaultWindowWidth  = 1340
	defaultWindowHeight = 860
	minWindowWidth      = 1020
	minWindowHeight     = 680
	maxWindowWidth      = 7680
	maxWindowHeight     = 4320
)

type windowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	X         int  `json:"x"`
	Y         int  `json:"y"`
	HasPos    bool `json:"hasPos,omitempty"`
	Maximised bool `json:"maximised,omitempty"`
}

func defaultWindowState() windowState {
	return windowState{
		Width:  defaultWindowWidth,
		Height: defaultWindowHeight,
	}
}

func windowStatePath() string {
	dir, err := store.DefaultDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "window-state.json")
}

func sanitizeWindowState(st windowState) windowState {
	if st.Width < minWindowWidth || st.Width > maxWindowWidth {
		st.Width = defaultWindowWidth
	}
	if st.Height < minWindowHeight || st.Height > maxWindowHeight {
		st.Height = defaultWindowHeight
	}
	if st.HasPos {
		if st.X < -maxWindowWidth || st.X > maxWindowWidth || st.Y < -maxWindowHeight || st.Y > maxWindowHeight {
			st.HasPos = false
			st.X, st.Y = 0, 0
		}
	}
	return st
}

func loadWindowState() windowState {
	return loadWindowStateFrom(windowStatePath())
}

func loadWindowStateFrom(path string) windowState {
	if path == "" {
		return defaultWindowState()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return defaultWindowState()
	}
	var st windowState
	if err := json.Unmarshal(data, &st); err != nil {
		return defaultWindowState()
	}
	return sanitizeWindowState(st)
}

func saveWindowStateTo(path string, st windowState) error {
	if path == "" {
		return nil
	}
	st = sanitizeWindowState(st)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func clampWindowToScreens(st windowState, screens []runtime.Screen) (w, h, x, y int, applyPos bool) {
	st = sanitizeWindowState(st)
	w, h, x, y = st.Width, st.Height, st.X, st.Y

	if len(screens) == 0 {
		return w, h, x, y, st.HasPos && !st.Maximised
	}

	maxW, maxH := 0, 0
	for _, sc := range screens {
		sw, sh := sc.Size.Width, sc.Size.Height
		if sw == 0 {
			sw = sc.Width
		}
		if sh == 0 {
			sh = sc.Height
		}
		if sw > maxW {
			maxW = sw
		}
		if sh > maxH {
			maxH = sh
		}
	}
	if maxW >= minWindowWidth && w > maxW {
		w = maxW
	}
	if maxH >= minWindowHeight && h > maxH {
		h = maxH
	}

	if !st.HasPos || st.Maximised {
		return w, h, x, y, false
	}

	// On a single display, clamp position so the titlebar stays reachable on screen.
	if len(screens) == 1 && maxW > 0 && maxH > 0 {
		if x < 0 {
			x = 0
		}
		if maxX := max(0, maxW-min(w, 240)); x > maxX {
			x = maxX
		}
		if y < 0 {
			y = 0
		}
		if maxY := max(0, maxH-120); y > maxY {
			y = maxY
		}
	}
	return w, h, x, y, true
}

func (a *App) restoreWindowState(ctx context.Context) {
	a.winMu.Lock()
	st := a.winState
	a.winMu.Unlock()

	screens, _ := runtime.ScreenGetAll(ctx)
	w, h, x, y, applyPos := clampWindowToScreens(st, screens)
	if !st.Maximised && (w != st.Width || h != st.Height) {
		runtime.WindowSetSize(ctx, w, h)
	}
	if applyPos {
		runtime.WindowSetPosition(ctx, x, y)
	}
}

func (a *App) SaveWindowState() {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return
	}
	a.winMu.Lock()
	if !a.winReady {
		a.winMu.Unlock()
		return
	}
	a.winMu.Unlock()
	if runtime.WindowIsMinimised(ctx) || runtime.WindowIsFullscreen(ctx) {
		return
	}

	a.winMu.Lock()
	prev := a.winState
	next := prev
	if runtime.WindowIsMaximised(ctx) {
		next.Maximised = true
		if next.Width < minWindowWidth || next.Height < minWindowHeight {
			w, h := runtime.WindowGetSize(ctx)
			if w >= minWindowWidth && h >= minWindowHeight {
				next.Width, next.Height = w, h
			}
		}
	} else {
		w, h := runtime.WindowGetSize(ctx)
		if w < minWindowWidth || h < minWindowHeight {
			a.winMu.Unlock()
			return
		}
		x, y := runtime.WindowGetPosition(ctx)
		next = sanitizeWindowState(windowState{
			Width:     w,
			Height:    h,
			X:         x,
			Y:         y,
			HasPos:    true,
			Maximised: false,
		})
	}
	if next == prev && prev.HasPos {
		a.winMu.Unlock()
		return
	}
	a.winState = next
	a.winMu.Unlock()

	_ = saveWindowStateTo(windowStatePath(), next)
}
