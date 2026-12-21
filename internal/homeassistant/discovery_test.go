package homeassistant

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden discovery payloads in testdata/")

func decodeDiscovery(t *testing.T, payload []byte) DiscoveryConfig {
	t.Helper()
	var cfg DiscoveryConfig
	if err := json.Unmarshal(payload, &cfg); err != nil {
		t.Fatalf("discovery payload is not valid JSON: %v\n%s", err, payload)
	}
	return cfg
}

// TestBuildDiscoveryUnitOverride covers when the live (OCR) unit is used: Home
// Assistant validates units against a device class, so with a known device
// class the rule's unit always wins; without one, the live unit wins when
// present.
func TestBuildDiscoveryUnitOverride(t *testing.T) {
	tests := []struct {
		name, sensor, override, want string
	}{
		{"device class ignores garbled OCR unit", "solar_radiation_north", "wim2", "W/m²"},
		{"device class ignores OCR unit spelling", "air_temperature", "celsius", "°C"},
		{"device class ignores OCR unit for wind direction", "wind_direction", "deg", "°"},
		{"device class with empty override keeps rule unit", "tide_level", "", "m"},
		{"no device class takes the live unit", "turbidity", "FNU", "FNU"},
		{"no device class, no live unit keeps rule unit", "salinity", "", "PSU"},
		{"no rule takes the live unit", "depth", "m", "m"},
		{"no rule, no live unit has no unit", "mystery_sensor", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, payload, err := BuildDiscovery(tc.sensor, "homeassistant", tc.override)
			if err != nil {
				t.Fatalf("BuildDiscovery: %v", err)
			}
			if got := decodeDiscovery(t, payload).UnitOfMeasurement; got != tc.want {
				t.Errorf("unit_of_measurement = %q, want %q", got, tc.want)
			}
		})
	}
}

// Home Assistant only accepts the measurement_angle state class on a
// wind_direction sensor measured in degrees.
func TestMeasurementAngleRulesAreWindDirectionInDegrees(t *testing.T) {
	found := false
	for _, rule := range classRules {
		if rule.meta.StateClass != "measurement_angle" {
			continue
		}
		found = true
		if rule.meta.DeviceClass != "wind_direction" || rule.meta.Unit != "°" {
			t.Errorf("rule %q: measurement_angle with device_class %q and unit %q, want wind_direction and °",
				rule.substr, rule.meta.DeviceClass, rule.meta.Unit)
		}
	}
	if !found {
		t.Error("no rule uses measurement_angle; wind direction should")
	}
}

func TestMetaForUnknownSensor(t *testing.T) {
	if got := MetaFor("mystery_sensor"); got != (SensorMeta{}) {
		t.Errorf("MetaFor(unknown) = %+v, want zero value", got)
	}
	if got := MetaFor("Wind_Direction"); got.DeviceClass != "wind_direction" {
		t.Errorf("MetaFor(\"Wind_Direction\") = %+v, want the wind_direction rule (case-insensitive)", got)
	}
}

func TestBuildDiscoveryTopics(t *testing.T) {
	topic, payload, err := BuildDiscovery("air_temperature", "ha-test", "°C")
	if err != nil {
		t.Fatalf("BuildDiscovery: %v", err)
	}
	if want := "ha-test/sensor/stri_bocas_air_temperature/config"; topic != want {
		t.Errorf("config topic = %q, want %q", topic, want)
	}
	cfg := decodeDiscovery(t, payload)
	if cfg.UniqueID != "stri_bocas_air_temperature" {
		t.Errorf("unique_id = %q", cfg.UniqueID)
	}
	if got, want := cfg.StateTopic, StateTopic("air_temperature", "ha-test"); got != want {
		t.Errorf("state_topic = %q, want StateTopic() = %q", got, want)
	}
}

func TestToTitle(t *testing.T) {
	tests := []struct{ in, want string }{
		{"air_temperature", "Air Temperature"},
		{"ph", "Ph"},
		{"chlorophyll_a", "Chlorophyll A"},
		{"solar_radiation_north", "Solar Radiation North"},
		{"a__b", "A  B"},
	}
	for _, tc := range tests {
		if got := toTitle(tc.in); got != tc.want {
			t.Errorf("toTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestBuildDiscoveryGolden pins the full payloads Home Assistant receives for
// a few representative sensors. Run `go test ./internal/homeassistant -update`
// after an intentional payload change, and review the diff: these are live
// entity configs.
func TestBuildDiscoveryGolden(t *testing.T) {
	tests := []struct{ sensor, readingUnit string }{
		{"wind_direction", "°"},
		{"air_temperature", "°C"},
		{"conductivity", "mS/cm"},
		{"ph", ""},
	}
	for _, tc := range tests {
		t.Run(tc.sensor, func(t *testing.T) {
			_, payload, err := BuildDiscovery(tc.sensor, "homeassistant", tc.readingUnit)
			if err != nil {
				t.Fatalf("BuildDiscovery: %v", err)
			}
			var got bytes.Buffer
			if err := json.Indent(&got, payload, "", "  "); err != nil {
				t.Fatalf("indent: %v", err)
			}
			got.WriteByte('\n')

			path := filepath.Join("testdata", "discovery", tc.sensor+".json")
			if *update {
				if err := os.WriteFile(path, got.Bytes(), 0o644); err != nil {
					t.Fatalf("updating golden: %v", err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("reading golden (run with -update to create it): %v", err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("payload differs from %s\n got: %s\nwant: %s", path, got.Bytes(), want)
			}
		})
	}
}
