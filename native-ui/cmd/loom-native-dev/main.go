// Command loom-native-dev runs the MyGo desktop for development and packaging.
package main

import (
	"log"

	"loom/native-ui"
)

func main() {
	if err := nativeui.RunDesktop(); err != nil {
		log.Fatal(err)
	}
}
