// A disposable static test service, never packaged with the application.
package main

import (
	"os"
	"os/signal"
	"syscall"
)

const marker = "/data/items/value"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "health":
			b, err := os.ReadFile(marker)
			if err != nil || len(b) == 0 || os.Getenv("FIXTURE") != "42" {
				os.Exit(1)
			}
		case "change":
			if os.WriteFile(marker, []byte("post-restore"), 0640) != nil {
				os.Exit(1)
			}
		case "wait":
			await()
		case "fail":
			os.Exit(1)
		}
		return
	}
	if os.MkdirAll("/data/items", 0750) != nil {
		os.Exit(1)
	}
	if _, err := os.Stat(marker); os.IsNotExist(err) {
		if os.WriteFile(marker, []byte("fixture-v1"), 0640) != nil {
			os.Exit(1)
		}
		if os.Mkdir("/data/empty", 0700) != nil {
			os.Exit(1)
		}
	}
	await()
}
func await() {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM)
	<-stop
}
