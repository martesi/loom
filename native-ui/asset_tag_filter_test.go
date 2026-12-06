package nativeui

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"loom/internal/service"
)

func TestAssetTagFilterCatalogUsesExactNamesAndSafeUniqueLabels(t *testing.T) {
	longName := "long-" + strings.Repeat("界", 100)
	invalidName := string([]byte{0xff, 0x80, 'x'})
	names := []string{"", "All tags", "Case", "case", longName, invalidName}
	sort.Strings(names)
	catalog := buildAssetTagFilterCatalog([]service.LibraryRow{{Tags: names}, {Tags: []string{"Case", "case"}}})
	if catalog.totalUnique != uint64(len(names)) || catalog.omittedUnique != 0 {
		t.Fatalf("catalog counts = unique %d omitted %d, want %d/0", catalog.totalUnique, catalog.omittedUnique, len(names))
	}
	if catalog.totalBytes != tagNameBytes(names) {
		t.Fatalf("total unique tag-name bytes = %d, want %d", catalog.totalBytes, tagNameBytes(names))
	}
	if len(catalog.labels) != len(names)+1 || catalog.labels[0] != allAssetTagsLabel {
		t.Fatalf("choice labels = %#v", catalog.labels)
	}
	seenLabels := make(map[string]bool, len(catalog.labels))
	for _, label := range catalog.labels {
		if seenLabels[label] {
			t.Fatalf("duplicate select identity label %q", label)
		}
		seenLabels[label] = true
		if !utf8.ValidString(label) {
			t.Fatalf("select label is invalid UTF-8: %q", label)
		}
	}
	if catalog.labelForKey(0) != allAssetTagsLabel {
		t.Fatalf("All sentinel label = %q", catalog.labelForKey(0))
	}
	if key, ok := catalog.keyForLabel(allAssetTagsLabel); !ok || key != 0 {
		t.Fatalf("All sentinel identity = %d, found=%v", key, ok)
	}

	keyFor := func(name string) int {
		t.Helper()
		for _, option := range catalog.options {
			if option.name == name {
				return option.key
			}
		}
		t.Fatalf("catalog omitted expected name %q", name)
		return 0
	}
	for _, name := range names {
		key := keyFor(name)
		if !catalog.matches(service.LibraryRow{Tags: []string{name}}, key) {
			t.Errorf("exact tag %q did not match its option", name)
		}
	}
	if catalog.matches(service.LibraryRow{Tags: []string{"case"}}, keyFor("Case")) ||
		catalog.matches(service.LibraryRow{Tags: []string{"Case"}}, keyFor("case")) {
		t.Fatal("tag matching was not exact and case-sensitive")
	}
	if catalog.matches(service.LibraryRow{Tags: []string{longName + "suffix"}}, keyFor(longName)) {
		t.Fatal("clipped display label performed prefix matching")
	}
	longLabel := catalog.labelForKey(keyFor(longName))
	if len([]rune(longLabel)) > assetTagFilterMaxRunes+40 || !strings.Contains(longLabel, "bytes]") {
		t.Fatalf("long option label was not safely bounded: %q", longLabel)
	}
	invalidLabel := catalog.labelForKey(keyFor(invalidName))
	if !strings.Contains(invalidLabel, "non-printable name") || strings.ContainsRune(invalidLabel, utf8.RuneError) {
		t.Fatalf("invalid UTF-8 option was not shown as safe diagnostic text: %q", invalidLabel)
	}
	if key, ok := catalog.keyForLabel(catalog.labelForKey(keyFor("All tags"))); !ok || key != keyFor("All tags") {
		t.Fatal("user tag named All tags resolved to the All sentinel")
	}
	if catalog.labelForKey(keyFor("All tags")) == allAssetTagsLabel {
		t.Fatal("user tag label collided with the All sentinel")
	}
}

func TestAssetTagFilterCatalogBoundsOptionsAndReportsCompleteOmissions(t *testing.T) {
	names := make([]string, assetTagFilterMaxOptions+5)
	for index := range names {
		names[index] = fmt.Sprintf("bulk-%03d", index)
	}
	oversized := strings.Repeat("x", assetTagFilterMaxBytes+1)
	names = append(names, oversized)
	sort.Strings(names)
	catalog := buildAssetTagFilterCatalog([]service.LibraryRow{{Tags: names}})
	if len(catalog.options) != assetTagFilterMaxOptions {
		t.Fatalf("bounded option count = %d, want %d", len(catalog.options), assetTagFilterMaxOptions)
	}
	if len(catalog.labels) != assetTagFilterMaxOptions+1 {
		t.Fatalf("select label count = %d, want All plus bounded options", len(catalog.labels))
	}
	wantBytes := tagNameBytes(names)
	wantOmittedBytes := uint64(len(oversized))
	for _, name := range names[assetTagFilterMaxOptions:] {
		if name != oversized {
			wantOmittedBytes += uint64(len(name))
		}
	}
	if catalog.totalUnique != uint64(len(names)) || catalog.totalBytes != wantBytes ||
		catalog.omittedUnique != uint64(len(names)-assetTagFilterMaxOptions) || catalog.omittedBytes != wantOmittedBytes {
		t.Fatalf("catalog totals unique=%d bytes=%d omitted=%d omittedBytes=%d; want %d/%d/%d/%d",
			catalog.totalUnique, catalog.totalBytes, catalog.omittedUnique, catalog.omittedBytes,
			len(names), wantBytes, len(names)-assetTagFilterMaxOptions, wantOmittedBytes)
	}
	if !strings.Contains(catalog.notice(), fmt.Sprintf("%d omitted", catalog.omittedUnique)) ||
		!strings.Contains(catalog.notice(), fmt.Sprintf("%d omitted name bytes", catalog.omittedBytes)) ||
		!strings.Contains(catalog.notice(), fmt.Sprintf("%d total name bytes", catalog.totalBytes)) {
		t.Fatalf("incomplete catalog notice is not explicit: %q", catalog.notice())
	}
	if catalog.matches(service.LibraryRow{Tags: []string{names[len(names)-1]}}, len(catalog.options)) {
		t.Fatal("an omitted name matched the last visible option")
	}

	rows := []service.LibraryRow{{Tags: names[:len(names)/2]}, {Tags: names[len(names)/2:]}}
	first := buildAssetTagFilterCatalog(rows)
	second := buildAssetTagFilterCatalog([]service.LibraryRow{rows[1], rows[0]})
	if strings.Join(first.labels, "\x00") != strings.Join(second.labels, "\x00") {
		t.Fatal("catalog order changed with loaded row order")
	}
}

func TestAssetTagFilterCatalogSkipsOversizedNameAndContinues(t *testing.T) {
	oversized := "a" + strings.Repeat("x", assetTagFilterMaxBytes)
	catalog := buildAssetTagFilterCatalog([]service.LibraryRow{{Tags: []string{"z", oversized}}})
	if catalog.unavailable || catalog.totalUnique != 2 || catalog.totalBytes != uint64(len(oversized)+1) ||
		catalog.omittedUnique != 1 || catalog.omittedBytes != uint64(len(oversized)) {
		t.Fatalf("oversized-name catalog = %+v", catalog)
	}
	if len(catalog.options) != 1 || catalog.options[0].name != "z" {
		t.Fatalf("catalog did not continue to a later small option: %#v", catalog.options)
	}
}

func TestAssetTagFilterCatalogMatchesReferenceAndDoesNotMutateSharedRows(t *testing.T) {
	random := rand.New(rand.NewSource(19))
	seed := []string{"z", "Case", "case", "é", "e\u0301", "", "same", "same", string([]byte{0xff})}
	for permutation := 0; permutation < 32; permutation++ {
		shared := append([]string(nil), seed...)
		random.Shuffle(len(shared), func(i, j int) { shared[i], shared[j] = shared[j], shared[i] })
		rows := []service.LibraryRow{
			{Tags: shared},
			{Tags: shared},
			{Tags: shared[1:]},
			{Tags: append([]string{"same", "\x00tag"}, shared...)},
		}
		if &rows[0].Tags[0] != &rows[1].Tags[0] || &rows[0].Tags[1] != &rows[2].Tags[0] {
			t.Fatal("fixture rows do not share the expected tag backing storage")
		}
		before := make([][]string, len(rows))
		for i := range rows {
			before[i] = append([]string(nil), rows[i].Tags...)
		}
		want := referenceAssetTagFilterCatalog(rows)
		got := buildAssetTagFilterCatalog(rows)
		if got.unavailable || !reflect.DeepEqual(got.options, want.options) ||
			!reflect.DeepEqual(got.labels, want.labels) || !reflect.DeepEqual(got.keysByLabel, want.keysByLabel) ||
			got.totalUnique != want.totalUnique || got.totalBytes != want.totalBytes ||
			got.omittedUnique != want.omittedUnique || got.omittedBytes != want.omittedBytes {
			t.Fatalf("permutation %d catalog differs from copy-sort reference:\n got=%+v\nwant=%+v", permutation, got, want)
		}
		for i := range rows {
			if !reflect.DeepEqual(rows[i].Tags, before[i]) {
				t.Fatalf("permutation %d mutated row %d tags: got %q, want %q", permutation, i, rows[i].Tags, before[i])
			}
		}
	}
}

func TestAssetTagFilterCatalogFailsClosedAtEveryWorkBudget(t *testing.T) {
	base := []service.LibraryRow{{Tags: []string{"tag"}}}
	cases := []struct {
		name   string
		limits assetTagFilterWorkLimits
	}{
		{name: "row visits", limits: func() assetTagFilterWorkLimits { l := defaultAssetTagFilterWorkLimits(); l.rowVisits = 0; return l }()},
		{name: "tag visits", limits: func() assetTagFilterWorkLimits { l := defaultAssetTagFilterWorkLimits(); l.tagVisits = 0; return l }()},
		{name: "byte comparisons", limits: func() assetTagFilterWorkLimits { l := defaultAssetTagFilterWorkLimits(); l.compareBytes = 0; return l }()},
		{name: "label validation", limits: func() assetTagFilterWorkLimits {
			l := defaultAssetTagFilterWorkLimits()
			l.labelWorkBytes = 0
			return l
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertUnavailableAssetTagCatalog(t, buildAssetTagFilterCatalogWithLimits(base, tc.limits))
		})
	}

	limits := defaultAssetTagFilterWorkLimits()
	limits.rowVisits, limits.tagVisits, limits.compareBytes = 2, 2, 4
	limits.labelWorkBytes, _ = assetTagFilterLabelWorkCost("tag")
	if catalog := buildAssetTagFilterCatalogWithLimits(base, limits); catalog.unavailable || len(catalog.options) != 1 {
		t.Fatalf("catalog failed at the exact accepted work limits: %+v", catalog)
	}

	limits = defaultAssetTagFilterWorkLimits()
	limits.compareBytes = 6_000
	longPrefix := strings.Repeat("common-prefix-", 400)
	longRows := []service.LibraryRow{{Tags: []string{longPrefix + "a", longPrefix + "b"}}}
	assertUnavailableAssetTagCatalog(t, buildAssetTagFilterCatalogWithLimits(longRows, limits))

	used := ^uint64(0) - 1
	if !consumeAssetTagWork(&used, 1, ^uint64(0)) || consumeAssetTagWork(&used, 1, ^uint64(0)) {
		t.Fatalf("work counter did not reject overflow at uint64 boundary: %d", used)
	}
	count := ^uint64(0)
	if addAssetTagCount(&count, 1) {
		t.Fatal("catalog count accepted uint64 overflow")
	}
}

func assertUnavailableAssetTagCatalog(t *testing.T, catalog assetTagFilterCatalog) {
	t.Helper()
	if !catalog.unavailable || len(catalog.options) != 0 ||
		!reflect.DeepEqual(catalog.labels, []string{allAssetTagsLabel}) ||
		catalog.totalUnique != 0 || catalog.totalBytes != 0 || catalog.omittedUnique != 0 || catalog.omittedBytes != 0 {
		t.Fatalf("work exhaustion returned partial tag state: %+v", catalog)
	}
	if !strings.Contains(catalog.notice(), "unavailable") || strings.Contains(catalog.notice(), "unique names") ||
		!catalog.matches(service.LibraryRow{Tags: []string{"tag"}}, 0) ||
		catalog.matches(service.LibraryRow{Tags: []string{"tag"}}, 1) {
		t.Fatalf("unavailable catalog notice/filter is misleading: %q", catalog.notice())
	}
}

func referenceAssetTagFilterCatalog(rows []service.LibraryRow) assetTagFilterCatalog {
	catalog := emptyAssetTagFilterCatalog(false)
	var names []string
	for _, row := range rows {
		names = append(names, row.Tags...)
	}
	sort.Strings(names)
	usedBytes := 0
	for i, name := range names {
		if i > 0 && name == names[i-1] {
			continue
		}
		catalog.totalUnique++
		catalog.totalBytes += uint64(len(name))
		if len(catalog.options) < assetTagFilterMaxOptions && len(name) <= assetTagFilterMaxBytes-usedBytes {
			key := len(catalog.options) + 1
			label := assetTagFilterLabel(key, name)
			catalog.options = append(catalog.options, assetTagFilterOption{key: key, name: name, label: label})
			catalog.labels = append(catalog.labels, label)
			catalog.keysByLabel[label] = key
			usedBytes += len(name)
		} else {
			catalog.omittedUnique++
			catalog.omittedBytes += uint64(len(name))
		}
	}
	return catalog
}

func tagNameBytes(names []string) uint64 {
	var total uint64
	for _, name := range names {
		total += uint64(len(name))
	}
	return total
}
