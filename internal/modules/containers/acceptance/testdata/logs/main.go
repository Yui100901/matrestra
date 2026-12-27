// A disposable producer for the log reader's restricted-socket test.
package main

import (
	"fmt"
	"os"
	"time"
)

func main() {
	if len(os.Args) > 1 {
		return
	}
	fmt.Println("first")
	time.Sleep(100 * time.Millisecond)
	fmt.Fprintln(os.Stderr, "second")
}
