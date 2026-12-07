package chronolayout

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type goldenFixture struct {
	Input    Input      `json:"input"`
	Expected Projection `json:"expected"`
}

func TestWailsGoldenLayouts(t *testing.T) {
	paths, err := filepath.Glob("testdata/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no Wails golden fixtures")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var fixture goldenFixture
			if err := json.Unmarshal(data, &fixture); err != nil {
				t.Fatal(err)
			}
			got, err := LayoutChronologicalGraph(fixture.Input)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, fixture.Expected) {
				want, _ := json.MarshalIndent(fixture.Expected, "", "  ")
				actual, _ := json.MarshalIndent(got, "", "  ")
				t.Fatalf("projection mismatch\nwant: %s\n got: %s", want, actual)
			}
		})
	}
}
