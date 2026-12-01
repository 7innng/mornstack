//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework Carbon -framework QuartzCore
#include <stdlib.h>
#include "quickcapture_darwin.h"
*/
import "C"

import (
	"encoding/json"
	"log/slog"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/7innng/mornstack/internal/model"
)

var (
	accessoryMu  sync.RWMutex
	accessoryApp *App
)

func (a *App) startDesktopAccessory() {
	accessoryMu.Lock()
	accessoryApp = a
	accessoryMu.Unlock()
	C.mornstackStartAccessory()
}

func (a *App) stopDesktopAccessory() {
	accessoryMu.Lock()
	if accessoryApp == a {
		accessoryApp = nil
	}
	accessoryMu.Unlock()
	C.mornstackStopAccessory()
}

func (a *App) toggleQuickCapturePanel() {
	C.mornstackToggleQuickCapture()
}

type quickCapturePayload struct {
	DateChoice string             `json:"dateChoice"`
	Text       string             `json:"text"`
	Images     []model.ImageInput `json:"images"`
}

//export mornstackQuickCaptureSubmit
func mornstackQuickCaptureSubmit(raw *C.char) *C.char {
	accessoryMu.RLock()
	app := accessoryApp
	accessoryMu.RUnlock()
	if app == nil {
		return C.CString("应用未就绪")
	}

	var payload quickCapturePayload
	if err := json.Unmarshal([]byte(C.GoString(raw)), &payload); err != nil {
		return C.CString("无法解析输入内容")
	}

	choice := model.Tomorrow
	if payload.DateChoice == string(model.Today) {
		choice = model.Today
	}

	// Wails v2's macOS event bridge owns JS strings on Go worker threads.
	// Keep storage and event delivery off the caller's Cocoa autorelease pool.
	saved := make(chan error, 1)
	go func() {
		item, err := app.AddTodo(model.AddTodoInput{
			ProjectID:  "",
			DateChoice: choice,
			Text:       payload.Text,
			Images:     payload.Images,
		})
		if err == nil {
			app.emit("todo:created", item)
		}
		saved <- err
	}()
	if err := <-saved; err != nil {
		pub := model.PublicError(err)
		slog.Warn("quick capture add todo failed", "code", pub.Code)
		return C.CString(pub.Message)
	}
	return nil
}

//export mornstackShowMainWindow
func mornstackShowMainWindow() {
	accessoryMu.RLock()
	app := accessoryApp
	accessoryMu.RUnlock()
	if app == nil {
		return
	}
	app.mu.RLock()
	ctx := app.ctx
	app.mu.RUnlock()
	if ctx != nil {
		runtime.WindowShow(ctx)
		runtime.WindowUnminimise(ctx)
	}
}
