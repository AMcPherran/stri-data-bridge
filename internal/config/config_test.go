package config

import (
	"strings"
	"testing"
	"time"
)

var allVars = []string{
	"MQTT_BROKER", "MQTT_USERNAME", "MQTT_PASSWORD",
	"MQTT_CLIENT_ID", "MQTT_TOPIC_PREFIX", "POLL_INTERVAL",
}

// setEnv clears every variable Load reads, then applies env.
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range allVars {
		t.Setenv(k, "")
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults",
			env:  map[string]string{"MQTT_BROKER": "tcp://mqtt.example.com:1883"},
			want: Config{
				MQTTBroker:   "tcp://mqtt.example.com:1883",
				MQTTClientID: "stri-data-bridge",
				PollInterval: 15 * time.Minute,
				TopicPrefix:  "homeassistant",
			},
		},
		{
			name: "everything set",
			env: map[string]string{
				"MQTT_BROKER":       "ssl://mqtt.example.com:8883",
				"MQTT_USERNAME":     "bridge",
				"MQTT_PASSWORD":     "example-password",
				"MQTT_CLIENT_ID":    "stri-dev",
				"MQTT_TOPIC_PREFIX": "ha-test",
				"POLL_INTERVAL":     "5m30s",
			},
			want: Config{
				MQTTBroker:   "ssl://mqtt.example.com:8883",
				MQTTUsername: "bridge",
				MQTTPassword: "example-password",
				MQTTClientID: "stri-dev",
				PollInterval: 5*time.Minute + 30*time.Second,
				TopicPrefix:  "ha-test",
			},
		},
		{
			name:    "broker is required",
			env:     map[string]string{},
			wantErr: "MQTT_BROKER is required",
		},
		{
			name:    "poll interval must be a Go duration",
			env:     map[string]string{"MQTT_BROKER": "tcp://mqtt.example.com:1883", "POLL_INTERVAL": "15"},
			wantErr: `invalid POLL_INTERVAL "15"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setEnv(t, tc.env)
			got, err := Load()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Load() error = %v, want one containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if *got != tc.want {
				t.Errorf("Load() = %+v, want %+v", *got, tc.want)
			}
		})
	}
}
