//go:build !windows

package main

import "errors"

func registerAutoStart(bool) error { return errors.New("Disponível apenas no Windows") }
