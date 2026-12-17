//go:build !windows

package main

import "os"

var quitCh = make(chan struct{}, 1)

func RequestAppQuit() {
	select {
	case quitCh <- struct{}{}:
	default:
	}
}

func RunDesktopUI(_ *AppState, _ string) {
	<-quitCh
	os.Exit(0)
}
