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

// liveSensors lists every sensor the bridge publishes, with the unit its chart
// spec reports (main.go), and the entity metadata Home Assistant should get.
// The rule order in classRules matters here: e.g. specific_conductance must
// not fall through to conductivity, and phycocyanin/chlorophyll_a must not hit
// the "ph" rule.
var liveSensors = []struct {
	name        string
	readingUnit string
	unit        string
	deviceClass string
	stateClass  string
}{
	// Bocas_24hrs.png
	{"air_temperature", "°C", "°C", "temperature", "measurement"},
	{"relative_humidity", "%", "%", "humidity", "measurement"},
	{"wind_speed", "km/h", "km/h", "wind_speed", "measurement"},
	{"wind_direction", "°", "°", "wind_direction", "measurement_angle"},
	{"water_temperature", "°C", "°C", "temperature", "measurement"},
	{"rainfall", "mm", "mm", "precipitation", "measurement"},
	{"solar_radiation_north", "W/m²", "W/m²", "irradiance", "measurement"},
	{"solar_radiation_south", "W/m²", "W/m²", "irradiance", "measurement"},
	// BocasExosonde24H-Set1.png
	{"sonde_water_temperature", "°C", "°C", "temperature", "measurement"},
	{"specific_conductance", "µS/cm", "µS/cm", "", "measurement"},
	{"conductivity", "mS/cm", "mS/cm", "", "measurement"},
	{"total_dissolved_solids", "mg/L", "mg/L", "", "measurement"},
	{"salinity", "PSU", "PSU", "", "measurement"},
	{"dissolved_oxygen_pct", "%", "%", "", "measurement"},
	{"dissolved_oxygen", "mg/L", "mg/L", "", "measurement"},
	{"ph", "", "", "ph", "measurement"},
	{"sonde_battery_voltage", "V", "V", "voltage", "measurement"},
	// BocasExosonde24H-Set2.png
	// The sonde reports pressure in psi, but the pressure rule's device class
	// makes its hPa unit win. Pinned as current behaviour: changing it changes
	// a live entity's unit.
	{"pressure", "psi", "hPa", "pressure", "measurement"},
	{"depth", "m", "m", "", "measurement"},
	{"turbidity", "FNU", "FNU", "", "measurement"},
	{"phycocyanin", "RFU", "RFU", "", "measurement"},
	{"chlorophyll_a", "µg/L", "µg/L", "", "measurement"},
	{"fdom_qsu", "QSU", "QSU", "", "measurement"},
	{"fdom_rfu", "RFU", "RFU", "", "measurement"},
	// Bocas_sealevel24hrs.png
	{"tide_level", "m", "m", "distance", "measurement"},
	{"tide_offset", "m", "m", "distance", "measurement"},
	{"sealevel_battery_voltage", "V", "V", "voltage", "measurement"},
}

func decodeDiscovery(t *testing.T, payload []byte) DiscoveryConfig {
	t.Helper()
	var cfg DiscoveryConfig
	if err := json.Unmarshal(payload, &cfg); err != nil {
		t.Fatalf("discovery payload is not valid JSON: %v\n%s", err, payload)
	}
	return cfg
}

func TestBuildDiscoveryLiveSensors(t *testing.T) {
	for _, s := range liveSensors {
		t.Run(s.name, func(t *testing.T) {
			_, payload, err := BuildDiscovery(s.name, "homeassistant", s.readingUnit)
			if err != nil {
				t.Fatalf("BuildDiscovery: %v", err)
			}
			cfg := decodeDiscovery(t, payload)
			if cfg.UnitOfMeasurement != s.unit {
				t.Errorf("unit_of_measurement = %q, want %q", cfg.UnitOfMeasurement, s.unit)
			}
			if cfg.DeviceClass != s.deviceClass {
				t.Errorf("device_class = %q, want %q", cfg.DeviceClass, s.deviceClass)
			}
			if cfg.StateClass != s.stateClass {
				t.Errorf("state_class = %q, want %q", cfg.StateClass, s.stateClass)
			}
		})
	}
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
