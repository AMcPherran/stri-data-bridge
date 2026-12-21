package main

import (
	"image"
	"regexp"
	"testing"
)

// chartSizes are the pixel dimensions of each STRI chart, as noted next to its
// crop rectangles. A crop outside them reads empty space instead of a value.
var chartSizes = map[string]image.Point{
	"bocas_24hrs":    {1196, 952},
	"exosonde_set1":  {1198, 1100},
	"exosonde_set2":  {1198, 840},
	"sealevel_24hrs": {1200, 1051},
}

var snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// TestChartDefinitions guards the chart table: a crop/spec count mismatch
// silently drops a chart to the slower box-detection path, and a duplicate
// sensor name would make two readings share one Home Assistant entity.
func TestChartDefinitions(t *testing.T) {
	seenSensor := map[string]string{}
	seenChart := map[string]bool{}
	seenURL := map[string]bool{}

	for _, chart := range charts {
		t.Run(chart.Name, func(t *testing.T) {
			if seenChart[chart.Name] || seenURL[chart.URL] {
				t.Errorf("duplicate chart name or URL")
			}
			seenChart[chart.Name], seenURL[chart.URL] = true, true

			if len(chart.Specs) == 0 || len(chart.Crops) != len(chart.Specs) {
				t.Fatalf("%d crops for %d specs; they must match one-to-one", len(chart.Crops), len(chart.Specs))
			}

			size, ok := chartSizes[chart.Name]
			if !ok {
				t.Fatalf("no known image size for chart %q; add it to chartSizes", chart.Name)
			}
			bounds := image.Rectangle{Max: size}

			prevBottom := 0
			for i, spec := range chart.Specs {
				if !snakeCase.MatchString(spec.Name) {
					t.Errorf("sensor %q is not snake_case", spec.Name)
				}
				if other, dup := seenSensor[spec.Name]; dup {
					t.Errorf("sensor %q also defined in chart %q", spec.Name, other)
				}
				seenSensor[spec.Name] = chart.Name

				crop := chart.Crops[i]
				if crop.Empty() || !crop.In(bounds) {
					t.Errorf("crop %d (%s) %v is empty or outside the %v chart", i, spec.Name, crop, size)
				}
				// Specs are listed top to bottom, so crops must be too.
				if crop.Min.Y < prevBottom {
					t.Errorf("crop %d (%s) %v overlaps or precedes the crop above it", i, spec.Name, crop)
				}
				prevBottom = crop.Max.Y
			}
		})
	}
}
