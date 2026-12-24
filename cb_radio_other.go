//go:build !windows

package main

func ListPCVoices() []PCVoiceInfo {
	return nil
}

func SpeakPCVoice(text string, cfg CBVoiceSettings) error {
	return nil
}
