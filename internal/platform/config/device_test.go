package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceHTTPSConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(file, []byte(`{"data":"db","deviceListen":"[::1]:7443","deviceCert":"cert.pem","deviceKey":"default"}`), 0600); err != nil {
		t.Fatal(err)
	}
	env := func(k string) (string, bool) {
		return "env", k == "MATRESTRA_DEVICE_CERT" || k == "MATRESTRA_DEVICE_KEY"
	}
	c, err := Load([]string{"--config", file, "--device-key", "cli"}, env)
	if err != nil || c.DeviceListen != "[::1]:7443" || c.DeviceCert != "env" || c.DeviceKey != "cli" {
		t.Fatal("device settings precedence", err)
	}
	for _, args := range [][]string{{"--device-key", "CANARY"}, {"--device-listen", "127.0.0.1:7000", "--device-cert", "CANARY"}, {"--device-listen", "localhost:443", "--device-cert", "cert", "--device-key", "CANARY"}, {"--device-listen", "127.0.0.1:7331", "--device-cert", "cert", "--device-key", "CANARY"}} {
		_, err := Load(append([]string{"--data", "db"}, args...), func(string) (string, bool) { return "", false })
		if err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Fatal("invalid device setting or secret in diagnostics")
		}
	}
}
