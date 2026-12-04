package main

import (
	"log"

	"loom/frontend"
	"loom/internal/desktop"
)

func main() {
	if err := desktop.Run(frontend.Assets, desktop.Options{}); err != nil {
		log.Fatal(err)
	}
}
