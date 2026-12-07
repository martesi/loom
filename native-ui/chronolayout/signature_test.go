package chronolayout

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestWailsPreviousCacheUsesECMAScriptCompatibleSignature(t *testing.T) {
	fixture := readGoldenFixture(t, "signature-compatibility.json")
	if !math.Signbit(fixture.Input.Edges[0].PairingOrder) {
		t.Fatal("fixture must retain negative zero in the Go input")
	}
	signature := fixture.Input.Previous.Components[0].Signature
	for _, value := range []string{"<>&", "\u2028", "\u2029"} {
		if !strings.Contains(signature, value) {
			t.Errorf("Wails signature does not contain %q", value)
		}
	}
	if strings.Contains(signature, `\u2028`) || strings.Contains(signature, `\u2029`) {
		t.Fatal("Wails signature should contain literal U+2028 and U+2029")
	}
	if !strings.HasSuffix(signature, `,0]]]`) {
		t.Fatalf("negative zero was not normalized in the Wails signature: %q", signature)
	}
	got, err := LayoutChronologicalGraph(fixture.Input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, fixture.Expected) {
		t.Fatal("Previous cache entry with a Wails-generated signature was not reused")
	}
	if got.Components[0].Boxes[1].X != 540 || got.Components[0].Boxes[1].Y != 120 {
		t.Fatalf("cached coordinates changed: %+v", got.Components[0].Boxes[1])
	}
}

func TestFormatJSNumberMatchesJSONStringifySpelling(t *testing.T) {
	testCases := []struct {
		value float64
		want  string
	}{
		{math.Copysign(0, -1), "0"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{1e20, "100000000000000000000"},
		{1e21, "1e+21"},
		{1000000000000000100, "1000000000000000100"},
		{1.2345678901234567, "1.2345678901234567"},
		{math.SmallestNonzeroFloat64, "5e-324"},
		{math.MaxFloat64, "1.7976931348623157e+308"},
	}
	for _, testCase := range testCases {
		if got := formatJSNumber(testCase.value); got != testCase.want {
			t.Errorf("formatJSNumber(%.17g) = %q, want %q", testCase.value, got, testCase.want)
		}
	}
}

func TestComponentSignatureEscapesLikeJSONStringify(t *testing.T) {
	id := "a\x00\b\f\n\r\t\"\\\u2028\u2029<>&"
	group := componentInput{nodes: []Node{{ID: id, Width: 1, Height: 2}}}
	want := "[[[\"a\\u0000\\b\\f\\n\\r\\t\\\"\\\\" + "\u2028\u2029" + "<>&\",1,2]],[]]"
	if got := componentSignature(group); got != want {
		t.Fatalf("component signature = %q, want %q", got, want)
	}
}
