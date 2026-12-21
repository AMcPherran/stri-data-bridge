package main

import (
	"encoding/json"
	"testing"

	"github.com/AMcPherran/stri-data-bridge/internal/homeassistant"
)

type entityMeta struct{ unit, deviceClass, stateClass string }

// wantEntities is the Home Assistant metadata every sensor in charts should
// publish. It is checked against the chart table itself, so a sensor added to
// charts fails until its expected entity is written down here. The order of
// the rules in homeassistant.classRules matters: e.g. phycocyanin and
// chlorophyll_a contain "ph" and must not get the pH device class.
var wantEntities = map[string]entityMeta{
	// bocas_24hrs
	"air_temperature":       {"°C", "temperature", "measurement"},
	"relative_humidity":     {"%", "humidity", "measurement"},
	"wind_speed":            {"km/h", "wind_speed", "measurement"},
	"wind_direction":        {"°", "wind_direction", "measurement_angle"},
	"water_temperature":     {"°C", "temperature", "measurement"},
	"rainfall":              {"mm", "precipitation", "measurement"},
	"solar_radiation_north": {"W/m²", "irradiance", "measurement"},
	"solar_radiation_south": {"W/m²", "irradiance", "measurement"},
	// exosonde_set1
	"sonde_water_temperature": {"°C", "temperature", "measurement"},
	"specific_conductance":    {"µS/cm", "", "measurement"},
	"conductivity":            {"mS/cm", "", "measurement"},
	"total_dissolved_solids":  {"mg/L", "", "measurement"},
	"salinity":                {"PSU", "", "measurement"},
	"dissolved_oxygen_pct":    {"%", "", "measurement"},
	"dissolved_oxygen":        {"mg/L", "", "measurement"},
	"ph":                      {"", "ph", "measurement"},
	"sonde_battery_voltage":   {"V", "voltage", "measurement"},
	// exosonde_set2
	// The sonde reports psi, and HA's pressure device class accepts psi.
	"pressure":      {"psi", "pressure", "measurement"},
	"depth":         {"m", "", "measurement"},
	"turbidity":     {"FNU", "", "measurement"},
	"phycocyanin":   {"RFU", "", "measurement"},
	"chlorophyll_a": {"µg/L", "", "measurement"},
	"fdom_qsu":      {"QSU", "", "measurement"},
	"fdom_rfu":      {"RFU", "", "measurement"},
	// sealevel_24hrs
	"tide_level":               {"m", "distance", "measurement"},
	"tide_offset":              {"m", "distance", "measurement"},
	"sealevel_battery_voltage": {"V", "voltage", "measurement"},
}

// TestDiscoveryForEveryChartSensor builds each chart sensor's discovery
// payload from the unit its spec reports, as a reading would carry it, and
// checks the unit, device class and state class Home Assistant gets.
func TestDiscoveryForEveryChartSensor(t *testing.T) {
	seen := map[string]bool{}
	for _, chart := range charts {
		for _, spec := range chart.Specs {
			seen[spec.Name] = true
			t.Run(spec.Name, func(t *testing.T) {
				want, ok := wantEntities[spec.Name]
				if !ok {
					t.Fatalf("no expected Home Assistant entity for sensor %q; add it to wantEntities", spec.Name)
				}
				_, payload, err := homeassistant.BuildDiscovery(spec.Name, "homeassistant", spec.Unit)
				if err != nil {
					t.Fatalf("BuildDiscovery: %v", err)
				}
				var cfg homeassistant.DiscoveryConfig
				if err := json.Unmarshal(payload, &cfg); err != nil {
					t.Fatalf("discovery payload is not valid JSON: %v\n%s", err, payload)
				}
				if cfg.UnitOfMeasurement != want.unit {
					t.Errorf("unit_of_measurement = %q, want %q", cfg.UnitOfMeasurement, want.unit)
				}
				if cfg.DeviceClass != want.deviceClass {
					t.Errorf("device_class = %q, want %q", cfg.DeviceClass, want.deviceClass)
				}
				if cfg.StateClass != want.stateClass {
					t.Errorf("state_class = %q, want %q", cfg.StateClass, want.stateClass)
				}
			})
		}
	}
	for name := range wantEntities {
		if !seen[name] {
			t.Errorf("wantEntities has %q, which no chart defines", name)
		}
	}
}
