package main

import (
	"go/build"
	"testing"
)

func TestMainEntryPointBuildModes(t *testing.T) {
	for _, tags := range [][]string{nil, {"server"}} {
		ctx := build.Default
		ctx.BuildTags = tags
		matched, err := ctx.MatchFile(".", "main.go")
		if err != nil || !matched {
			t.Errorf("main.go with tags %v: matched = %v, err = %v", tags, matched, err)
		}
	}
}
