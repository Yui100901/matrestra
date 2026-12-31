package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	MetricsTokenFile string `json:"metricsTokenFile"`
	MQTTURL          string `json:"mqttUrl"`
	MQTTUser         string `json:"mqttUser"`
	MQTTPasswordFile string `json:"mqttPasswordFile"`
	MQTTCA           string `json:"mqttCa"`
	Listen           string `json:"listen"`
	Data             string `json:"data"`
	KeyFile          string `json:"keyFile"`
	WebDir           string `json:"webDir"`
	DeviceListen     string `json:"deviceListen"`
	DeviceCert       string `json:"deviceCert"`
	DeviceKey        string `json:"deviceKey"`
}

// Load resolves defaults < JSON < environment < command line. Unknown flags
// and parsing errors are intentionally not echoed (they may contain secrets).
func Load(args []string, lookup func(string) (string, bool)) (Config, error) {
	c := Config{Listen: "127.0.0.1:7331"}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	seen := map[string]bool{}
	values := map[string]string{}
	for _, name := range []string{"config", "listen", "metrics-token-file", "data", "key-file", "web-dir", "device-listen", "device-cert", "device-key", "mqtt-url", "mqtt-user", "mqtt-password-file", "mqtt-ca"} {
		fs.Func(name, "", func(value string) error {
			if seen[name] || strings.TrimSpace(value) == "" {
				return errors.New("duplicate or empty flag")
			}
			values[name] = value
			seen[name] = true
			return nil
		})
	}
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return Config{}, errors.New("invalid or duplicate option")
	}
	if path := values["config"]; path != "" {
		f, err := os.Open(path)
		if err != nil {
			return Config{}, errors.New("cannot open configuration")
		}
		defer f.Close()
		dec := json.NewDecoder(io.LimitReader(f, 65537))
		dec.DisallowUnknownFields()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
			return Config{}, errors.New("invalid configuration file")
		}
	}
	for name, p := range map[string]*string{"data": &c.Data, "listen": &c.Listen} {
		if value, ok := lookup("MATRESTRA_" + strings.ToUpper(name)); ok {
			*p = value
		}
		if seen[name] {
			*p = values[name]
		}
		if strings.TrimSpace(*p) == "" {
			return Config{}, fmt.Errorf("%s is required", name)
		}
	}
	if !validListen(c.Listen) {
		return Config{}, errors.New("listen must be an IP address and nonzero port")
	}
	data, err := filepath.Abs(c.Data)
	if err != nil || data == filepath.Dir(data) {
		return Config{}, errors.New("invalid data directory")
	}
	if val, ok := lookup("MATRESTRA_KEY_FILE"); ok {
		c.KeyFile = val
	}
	if seen["key-file"] {
		c.KeyFile = values["key-file"]
	}
	if val, ok := lookup("MATRESTRA_WEB_DIR"); ok {
		c.WebDir = val
	}
	if seen["web-dir"] {
		c.WebDir = values["web-dir"]
	}
	for name, p := range map[string]*string{"metrics-token-file": &c.MetricsTokenFile, "device-listen": &c.DeviceListen, "device-cert": &c.DeviceCert, "device-key": &c.DeviceKey, "mqtt-url": &c.MQTTURL, "mqtt-user": &c.MQTTUser, "mqtt-password-file": &c.MQTTPasswordFile, "mqtt-ca": &c.MQTTCA} {
		if val, ok := lookup("MATRESTRA_" + strings.ReplaceAll(strings.ToUpper(name), "-", "_")); ok {
			*p = val
		}
		if seen[name] {
			*p = values[name]
		}
	}
	if c.DeviceListen != "" || c.DeviceCert != "" || c.DeviceKey != "" {
		if !validListen(c.DeviceListen) || c.Listen == c.DeviceListen || strings.TrimSpace(c.DeviceCert) == "" || strings.TrimSpace(c.DeviceKey) == "" {
			return Config{}, errors.New("device TLS requires a separate IP:port, certificate and private key")
		}
	}
	if c.MQTTURL != "" || c.MQTTUser != "" || c.MQTTPasswordFile != "" || c.MQTTCA != "" {
		if c.MQTTURL == "" || c.MQTTUser == "" || c.MQTTPasswordFile == "" {
			return Config{}, errors.New("incomplete broker configuration")
		}
	}
	c.Data = data
	return c, nil
}

func validListen(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	n, errPort := strconv.ParseUint(port, 10, 16)
	return err == nil && errPort == nil && n > 0 && net.ParseIP(host) != nil
}
