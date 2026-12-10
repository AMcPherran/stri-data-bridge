package vision

import (
	"image"
	"image/color"
	"reflect"
	"strings"
	"testing"
)

// The image helpers are tested on small synthetic images rather than real STRI
// charts, so no chart images need to live in the repo.

func whiteGray(w, h int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

func blackRows(img *image.Gray, y0, y1 int) {
	for y := y0; y < y1; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			img.SetGray(x, y, color.Gray{Y: 0})
		}
	}
}

func blackColumn(img *image.Gray, x int) {
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		img.SetGray(x, y, color.Gray{Y: 0})
	}
}

func TestDetectBoxes(t *testing.T) {
	tests := []struct {
		name    string
		borders [][2]int // [y0, y1) black border bands
		h       int
		want    []image.Rectangle
	}{
		{
			name:    "three closed boxes",
			borders: [][2]int{{0, 3}, {20, 23}, {40, 43}, {57, 60}},
			h:       60,
			want: []image.Rectangle{
				image.Rect(0, 3, 50, 20),
				image.Rect(0, 23, 50, 40),
				image.Rect(0, 43, 50, 57),
			},
		},
		{
			name:    "last box runs to the bottom edge",
			borders: [][2]int{{0, 3}, {20, 23}},
			h:       40,
			want: []image.Rectangle{
				image.Rect(0, 3, 50, 20),
				image.Rect(0, 23, 50, 40),
			},
		},
		{
			name:    "gaps shorter than minBoxH are not boxes",
			borders: [][2]int{{0, 3}, {7, 10}, {30, 33}},
			h:       33,
			want: []image.Rectangle{
				image.Rect(0, 10, 50, 30),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img := whiteGray(50, tc.h)
			for _, b := range tc.borders {
				blackRows(img, b[0], b[1])
			}
			got := detectBoxes(img)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("detectBoxes = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDetectBoxesEmptyImage(t *testing.T) {
	if got := detectBoxes(image.NewGray(image.Rect(0, 0, 0, 0))); got != nil {
		t.Errorf("detectBoxes(empty) = %v, want nil", got)
	}
}

func TestFindValueColumnRight(t *testing.T) {
	// For a 100px-wide crop the scan skips the outer 100/15 = 6 columns and
	// stops at the midpoint, falling back to Max.X - skip = 94.
	tests := []struct {
		name    string
		columns []int
		want    int
	}{
		{"border found", []int{70}, 71},
		{"rightmost border wins", []int{60, 80}, 81},
		{"border inside the skipped edge is ignored", []int{97}, 94},
		{"border left of midpoint is ignored", []int{30}, 94},
		{"no border", nil, 94},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img := whiteGray(100, 40)
			for _, x := range tc.columns {
				blackColumn(img, x)
			}
			if got := findValueColumnRight(img); got != tc.want {
				t.Errorf("findValueColumnRight = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBinarizeImage(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 3, 1))
	img.SetGray(0, 0, color.Gray{Y: 159})
	img.SetGray(1, 0, color.Gray{Y: 160})
	img.SetGray(2, 0, color.Gray{Y: 10})

	out := binarizeImage(img, 160).(*image.Gray)
	if got, want := out.Pix, []uint8{0, 255, 0}; !reflect.DeepEqual(got, want) {
		t.Errorf("binarizeImage pixels = %v, want %v", got, want)
	}
}

func TestScaleUp2x(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 2, 1))
	img.SetGray(0, 0, color.Gray{Y: 0})
	img.SetGray(1, 0, color.Gray{Y: 255})

	out := scaleUp2x(img).(*image.Gray)
	if b := out.Bounds(); b != image.Rect(0, 0, 4, 2) {
		t.Fatalf("scaleUp2x bounds = %v, want 4x2", b)
	}
	want := []uint8{
		0, 0, 255, 255,
		0, 0, 255, 255,
	}
	if !reflect.DeepEqual(out.Pix, want) {
		t.Errorf("scaleUp2x pixels = %v, want %v", out.Pix, want)
	}
}

func TestEnhanceContrast(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 3, 1))
	img.SetGray(0, 0, color.Gray{Y: 100})
	img.SetGray(1, 0, color.Gray{Y: 125})
	img.SetGray(2, 0, color.Gray{Y: 150})

	out := enhanceContrast(img).(*image.Gray)
	if got, want := out.Pix, []uint8{0, 127, 255}; !reflect.DeepEqual(got, want) {
		t.Errorf("enhanceContrast pixels = %v, want %v", got, want)
	}

	flat := enhanceContrast(whiteGray(2, 2)).(*image.Gray)
	if got, want := flat.Pix, []uint8{0, 0, 0, 0}; !reflect.DeepEqual(got, want) {
		t.Errorf("enhanceContrast(flat) pixels = %v, want %v", got, want)
	}
}

func TestCropSidebar(t *testing.T) {
	img := whiteGray(1000, 500)
	// Mark the pixel that should land at the crop's origin: x = 67% of the
	// width, y = 12% of the height.
	img.SetGray(670, 60, color.Gray{Y: 0})

	out := cropSidebar(img)
	if b := out.Bounds(); b != image.Rect(0, 0, 150, 440) {
		t.Fatalf("cropSidebar bounds = %v, want (0,0)-(150,440)", b)
	}
	if r, _, _, _ := out.At(0, 0).RGBA(); r != 0 {
		t.Errorf("cropSidebar origin pixel not taken from (670,60)")
	}
}

func TestSubImage(t *testing.T) {
	img := whiteGray(20, 20)
	img.SetGray(5, 7, color.Gray{Y: 0})

	out := subImage(img, image.Rect(5, 7, 10, 12))
	if b := out.Bounds(); b != image.Rect(0, 0, 5, 5) {
		t.Fatalf("subImage bounds = %v, want 5x5 at origin", b)
	}
	if out.GrayAt(0, 0).Y != 0 || out.GrayAt(1, 0).Y != 255 {
		t.Errorf("subImage did not copy from the rectangle's origin")
	}
}

func TestExtractReadingsRejectsNonPNG(t *testing.T) {
	_, err := ExtractReadings([]byte("<html>not a chart</html>"), "bocas_24hrs", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "bocas_24hrs") {
		t.Fatalf("ExtractReadings(non-PNG) error = %v, want a decode error naming the chart", err)
	}
}
