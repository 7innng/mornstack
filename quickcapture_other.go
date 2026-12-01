//go:build !darwin

package main

func (a *App) startDesktopAccessory() {}
func (a *App) stopDesktopAccessory()  {}
func (a *App) toggleQuickCapturePanel() {}
