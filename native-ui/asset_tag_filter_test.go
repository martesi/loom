package nativeui

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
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
	if catalog.totalUnique != uint64(len(names)) {
		t.Fatalf("catalog counts = unique %d, want %d", catalog.totalUnique, len(names))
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

func TestAssetTagFilterCatalogKeepsAllOptionsAndLongNames(t *testing.T) {
	names := make([]string, 250)
	for i := range names {
		names[i] = fmt.Sprintf("bulk-%03d", i)
	}
	oversized := strings.Repeat("x", 20*1024)
	names = append(names, oversized)
	rows := make([]service.LibraryRow, 9000)
	for i := range rows {
		rows[i].Tags = []string{names[i%len(names)]}
	}
	catalog := buildAssetTagFilterCatalog(rows)
	if len(catalog.options) != len(names) || catalog.totalBytes != tagNameBytes(names) ||
		!catalog.matches(service.LibraryRow{Tags: []string{oversized}}, len(names)) {
		t.Fatalf("large catalog lost options: %d of %d", len(catalog.options), len(names))
	}
	slices.Reverse(rows)
	reversed := buildAssetTagFilterCatalog(rows)
	if !reflect.DeepEqual(catalog.labels, reversed.labels) {
		t.Fatal("catalog order changed with loaded row order")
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
		if !reflect.DeepEqual(got.options, want.options) ||
			!reflect.DeepEqual(got.labels, want.labels) || !reflect.DeepEqual(got.keysByLabel, want.keysByLabel) ||
			got.totalUnique != want.totalUnique || got.totalBytes != want.totalBytes {
			t.Fatalf("permutation %d catalog differs from copy-sort reference:\n got=%+v\nwant=%+v", permutation, got, want)
		}
		for i := range rows {
			if !reflect.DeepEqual(rows[i].Tags, before[i]) {
				t.Fatalf("permutation %d mutated row %d tags: got %q, want %q", permutation, i, rows[i].Tags, before[i])
			}
		}
	}
}

func TestAssetTagCatalogCancellationDoesNotReturnPartialChoices(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := collectAssetTagFilterCatalog(ctx, []service.LibraryRow{{Tags: []string{"tag"}}})
	if len(got.options) != 0 || got.labels != nil {
		t.Fatal("cancelled work returned choices")
	}
}

func referenceAssetTagFilterCatalog(rows []service.LibraryRow) assetTagFilterCatalog {
	catalog := assetTagFilterCatalog{options: []assetTagFilterOption{}, labels: []string{allAssetTagsLabel}, keysByLabel: map[string]int{allAssetTagsLabel: 0}}
	var names []string
	for _, row := range rows {
		names = append(names, row.Tags...)
	}
	sort.Strings(names)
	for i, name := range names {
		if i > 0 && name == names[i-1] {
			continue
		}
		catalog.totalUnique++
		catalog.totalBytes += uint64(len(name))
		key := len(catalog.options) + 1
		display := assetTagDisplayName(name)
		label := fmt.Sprintf("Tag option %d: %s", key, display)
		catalog.options = append(catalog.options, assetTagFilterOption{key, name, label, display})
		catalog.labels = append(catalog.labels, label)
		catalog.keysByLabel[label] = key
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
