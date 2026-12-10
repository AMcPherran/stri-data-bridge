package vision

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// approxEqual compares floats produced by repeated division (MaxVal recovery),
// which need not be bit-identical to the literal they print as.
func approxEqual(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func readFixtureLines(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ocr", name))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	// Split exactly as ExtractReadings does with Tesseract's output.
	return strings.Split(string(data), "\n")
}

func TestParseBoxValue(t *testing.T) {
	tests := []struct {
		in       string
		wantVal  float64
		wantUnit string
		wantOK   bool
	}{
		{"27.4 °C", 27.4, "°C", true},
		{"84.2%", 84.2, "%", true},
		{"8.7  km/hr", 8.7, "km/hr", true},
		{"135 deg", 135, "deg", true},
		{"-3.4 psi", -3.4, "psi", true},
		{"33,834.0 mg/l", 33834, "mg/l", true},
		{"8.1", 8.1, "", true},
		{"  12.5 mS/cm  ", 12.5, "mS/cm", true},
		{"1.23 Mic-gr/L", 1.23, "Mic-gr/L", true},
		{"0.5 m", 0.5, "m", true},
		// Leading noise without a number is skipped to the first number.
		{"Mic-gr/L 4.2", 4.2, "", true},
		{"", 0, "", false},
		{"abc", 0, "", false},
		{"-", 0, "", false},
		{",", 0, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			val, unit, ok := parseBoxValue(tc.in)
			if ok != tc.wantOK {
				t.Fatalf("parseBoxValue(%q) ok = %v, want %v", tc.in, ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if !approxEqual(val, tc.wantVal) || unit != tc.wantUnit {
				t.Errorf("parseBoxValue(%q) = (%v, %q), want (%v, %q)", tc.in, val, unit, tc.wantVal, tc.wantUnit)
			}
		})
	}
}

func TestFixOCRGarbles(t *testing.T) {
	tests := []struct{ in, want string }{
		{"2$.§ °C", "25.5 °C"},
		{"§12.0 mm", "512.0 mm"},
		{"27.4 celsius", "27.4 celsius"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := fixOCRGarbles(tc.in); got != tc.want {
			t.Errorf("fixOCRGarbles(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestBoxReading covers the per-box post-processing used by the hardcoded-crop
// path: decimal-point recovery (MaxVal), scaling (Scale) and unit selection.
func TestBoxReading(t *testing.T) {
	ph := SensorSpec{Name: "ph", Unit: "", MaxVal: 14}
	windSpeed := SensorSpec{Name: "wind_speed", UnitKey: "km", Unit: "km/h"}
	solar := SensorSpec{Name: "solar_radiation_north", UnitKey: "w/m", Unit: "W/m²"}
	ppm := SensorSpec{Name: "salinity_ppm", UnitKey: "ppt", Unit: "ppm", Scale: 1000}

	tests := []struct {
		name     string
		line     string
		spec     SensorSpec
		wantVal  float64
		wantUnit string
		wantOK   bool
	}{
		{"pH in range", "8.1", ph, 8.1, "", true},
		{"pH dropped decimal", "81", ph, 8.1, "", true},
		{"pH dropped decimal, two places", "814", ph, 8.14, "", true},
		{"pH exactly at MaxVal kept", "14", ph, 14, "", true},
		{"pH below 1 untouched", "0.5", ph, 0.5, "", true},
		{"spec without unit keeps OCR unit", "8.1 pH", ph, 8.1, "pH", true},
		{"MaxVal stops dividing below 1", "0.7", SensorSpec{Name: "x", MaxVal: 0.5}, 0.7, "", true},
		{"spec unit replaces OCR unit", "8.7 km/hr", windSpeed, 8.7, "km/h", true},
		{"spec unit replaces garbled OCR unit", "512 wim2", solar, 512, "W/m²", true},
		{"Scale converts units", "35.2 ppt", ppm, 35200, "ppm", true},
		{"negative value", "-3.4 psi", SensorSpec{Name: "pressure", Unit: "psi"}, -3.4, "psi", true},
		{"no number", "--", windSpeed, 0, "", false},
		{"empty", "", windSpeed, 0, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, ok := boxReading(tc.line, "chart", tc.spec)
			if ok != tc.wantOK {
				t.Fatalf("boxReading(%q) ok = %v, want %v", tc.line, ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if r.Name != tc.spec.Name || r.Chart != "chart" {
				t.Errorf("boxReading(%q) name/chart = %q/%q, want %q/%q", tc.line, r.Name, r.Chart, tc.spec.Name, "chart")
			}
			if !approxEqual(r.Value, tc.wantVal) || r.Unit != tc.wantUnit {
				t.Errorf("boxReading(%q) = (%v, %q), want (%v, %q)", tc.line, r.Value, r.Unit, tc.wantVal, tc.wantUnit)
			}
		})
	}
}

func TestNormaliseUnit(t *testing.T) {
	tests := []struct{ in, want string }{
		{"W/m2", "w/m2"},
		{"wim2", "w/m"},
		{"wim?", "w/m"},
		{"win2", "w/m"},
		{"WIN", "w/m"},
		{"winter", "winter"}, // too long to be a garbled W/m²
		{"Celsius", "celsius"},
	}
	for _, tc := range tests {
		if got := normaliseUnit(tc.in); got != tc.want {
			t.Errorf("normaliseUnit(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSensorFromUnit(t *testing.T) {
	tests := []struct{ in, want string }{
		{"km/hr", "wind_speed"},
		{"deg", "wind_direction"},
		{"FNU", "turbidity"},
		{"mg/L", "dissolved_oxygen"},
		{"moll", "dissolved_oxygen"},
		{"ppt", "salinity"},
		{"µS/cm", "conductivity"},
		{"usicem", "conductivity"},
		{"mS/cm", "conductivity"},
		{"Mic-gr/L", "chlorophyll"},
		{"wim2", "solar_radiation"},
		{"celsius", "temperature"},
		{"°C", "temperature"},
		{"mm", "rainfall"},
		{"%", "relative_humidity"},
		{"Volts", "battery_voltage"},
		{"vits", "battery_voltage"},
		{"psi", ""},
		{"", ""},
	}
	for _, tc := range tests {
		if got := sensorFromUnit(tc.in); got != tc.want {
			t.Errorf("sensorFromUnit(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestToSnakeCase(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Air Temperature", "air_temperature"},
		{"Wind Speed ", "wind_speed"},
		{"  Solar Radiation (North)", "solar_radiation_north"},
		{"pH", "ph"},
		{"Chlorophyll-a", "chlorophyll_a"},
	}
	for _, tc := range tests {
		if got := toSnakeCase(tc.in); got != tc.want {
			t.Errorf("toSnakeCase(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCollectCandidatesSkipsTimestamps(t *testing.T) {
	got := collectCandidates([]string{
		"22-Apr-2026 12:00 hrs", // would otherwise yield (0, "hrs")
		"x",                     // too short
		"27.4 celsius and 84.2%",
	})
	want := []candidate{{27.4, "celsius"}, {84.2, "%"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collectCandidates = %+v, want %+v", got, want)
	}
}

// bocas24hrsSpecs mirrors the Bocas_24hrs chart's spec list in main.go: two
// shared "celsius" rows and two shared "w/m" rows around unique anchors.
var bocas24hrsSpecs = []SensorSpec{
	{Name: "air_temperature", UnitKey: "celsius", Unit: "°C"},
	{Name: "relative_humidity", UnitKey: "%", Unit: "%"},
	{Name: "wind_speed", UnitKey: "km", Unit: "km/h"},
	{Name: "wind_direction", UnitKey: "deg", Unit: "°"},
	{Name: "water_temperature", UnitKey: "celsius", Unit: "°C"},
	{Name: "rainfall", UnitKey: "mm", Unit: "mm"},
	{Name: "solar_radiation_north", UnitKey: "w/m", Unit: "W/m²"},
	{Name: "solar_radiation_south", UnitKey: "w/m", Unit: "W/m²"},
}

func TestParseOrdered(t *testing.T) {
	r := func(name string, val float64, unit string) SensorReading {
		return SensorReading{Name: name, Value: val, Unit: unit, Chart: "bocas_24hrs"}
	}
	tests := []struct {
		fixture string
		want    []SensorReading
	}{
		{
			fixture: "bocas_24hrs_boxes.txt",
			want: []SensorReading{
				r("air_temperature", 27.4, "celsius"),
				r("relative_humidity", 84.2, "%"),
				r("wind_speed", 8.7, "km/hr"),
				r("wind_direction", 135, "deg"),
				r("water_temperature", 29.1, "celsius"),
				r("rainfall", 0, "mm"),
				r("solar_radiation_north", 512, "wim2"),
				r("solar_radiation_south", 498, "W/m2"),
			},
		},
		{
			// An unreadable first box must not shift water temperature's
			// value onto air temperature.
			fixture: "bocas_24hrs_missing_air_temp.txt",
			want: []SensorReading{
				r("relative_humidity", 84.2, "%"),
				r("wind_speed", 8.7, "km/hr"),
				r("wind_direction", 135, "deg"),
				r("water_temperature", 29.1, "celsius"),
				r("rainfall", 0, "mm"),
				r("solar_radiation_north", 512, "wim"),
				r("solar_radiation_south", 498, "W/m2"),
			},
		},
		{
			fixture: "bocas_24hrs_missing_south.txt",
			want: []SensorReading{
				r("air_temperature", 27.4, "celsius"),
				r("relative_humidity", 84.2, "%"),
				r("wind_speed", 8.7, "km/hr"),
				r("wind_direction", 135, "deg"),
				r("water_temperature", 29.1, "celsius"),
				r("rainfall", 0, "mm"),
				r("solar_radiation_north", 512, "wim2"),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.fixture, func(t *testing.T) {
			got := parseOrdered(readFixtureLines(t, tc.fixture), "bocas_24hrs", bocas24hrsSpecs)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("parseOrdered mismatch\n got: %+v\nwant: %+v", got, tc.want)
			}
		})
	}
}

func TestParseReadingsGeneric(t *testing.T) {
	got := parseReadings(readFixtureLines(t, "generic_sidebar.txt"), "sidebar")
	r := func(name string, val float64, unit string) SensorReading {
		return SensorReading{Name: name, Value: val, Unit: unit, Chart: "sidebar"}
	}
	want := []SensorReading{
		r("air_temperature", 27.4, "celsius"), // "Label: value unit"; the later 99.9 duplicate is ignored
		r("wind_speed", 8.7, "km/hr"),         // "Label - value unit"
		r("wind_direction", 135, "deg"),       // unit line, then a bare number
		r("relative_humidity", 84.2, "%"),     // number+unit inside noise
		r("solar_radiation", 512, "wim2"),     // garbled W/m²
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseReadings mismatch\n got: %+v\nwant: %+v", got, want)
	}
}
