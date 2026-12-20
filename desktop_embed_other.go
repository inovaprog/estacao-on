//go:build !linux || !cgo

package main

import "context"

func runEmbeddedDesktop(string, context.Context, context.CancelFunc, *Controller) bool { return false }
