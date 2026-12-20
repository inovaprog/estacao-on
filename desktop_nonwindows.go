//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
)

func acquireInstance() (func(), error)                                   { return func() {}, nil }
func showAppError(s string)                                              { fmt.Fprintln(os.Stderr, s) }
func runWindowsDesktop(*Controller, context.Context, context.CancelFunc) {}
