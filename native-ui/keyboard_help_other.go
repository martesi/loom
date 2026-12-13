//go:build !linux

package nativeui

func nativeQuestionMark(*Desktop) func() bool { return nil }
