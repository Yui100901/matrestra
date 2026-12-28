package main

import (
	"encoding/json"
	"io"
	"os"

	"github.com/Yui100901/matrestra/internal/modules/delivery/testdata/sshgit"
)

func main() {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	fixture, err := sshgit.Start(dir)
	if err != nil {
		panic(err)
	}
	defer fixture.Close()
	// Only the parent test process reads this private pipe.
	if err = json.NewEncoder(os.Stdout).Encode(map[string]string{"url": fixture.URL, "pin": fixture.Fingerprint, "key": string(fixture.Key)}); err != nil {
		panic(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}
