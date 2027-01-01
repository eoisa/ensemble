//go:build ensemble_desktop

// Package ui omits the browser console from the native desktop service.
// The host renders its own views and connects over a private Unix socket.
package ui

import "net/http"

func Console() http.Handler { return http.NotFoundHandler() }
