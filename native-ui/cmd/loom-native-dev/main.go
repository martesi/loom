// Command loom-native-dev runs the opt-in MyGo repository workspace. It is
// intentionally separate from Loom's production Wails and server binaries.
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
