//go:build !windows

package main

import "fmt"

func ListPCVoices() []PCVoiceInfo {
	return nil
}

func SynthesizeCBWav(hub *CBAudioHub, text string, cfg CBVoiceSettings) ([]byte, string, error) {
	return nil, "", fmt.Errorf("voice synthesis requires Windows")
}

func PlayWAVOnPC(wav []byte) {}
