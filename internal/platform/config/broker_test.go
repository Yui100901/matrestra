package config

import (
	"strings"
	"testing"
)

func TestMQTTSettings(t *testing.T) {
	env := func(key string) (string, bool) {
		v, ok := map[string]string{"MATRESTRA_MQTT_URL": "mqtts://broker:8883", "MATRESTRA_MQTT_USER": "bridge", "MATRESTRA_MQTT_PASSWORD_FILE": "private"}[key]
		return v, ok
	}
	c, err := Load([]string{"--data", "db", "--mqtt-user", "cli", "--mqtt-ca", "root.pem"}, env)
	if err != nil || c.MQTTUser != "cli" || c.MQTTPasswordFile != "private" || c.MQTTCA != "root.pem" || c.DeviceListen != "" {
		t.Fatal("independent broker", err)
	}
	if _, err = Load([]string{"--data", "db", "--mqtt-password-file", "CANARY"}, func(string) (string, bool) { return "", false }); err == nil || strings.Contains(err.Error(), "CANARY") {
		t.Fatal("configuration leak")
	}
}
