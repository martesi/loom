package nativeui

import (
	"fmt"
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
	if catalog.totalUnique != len(names) || catalog.omittedUnique != 0 {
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
	if catalog.totalUnique != len(names) || catalog.totalBytes != wantBytes ||
		catalog.omittedUnique != len(names)-assetTagFilterMaxOptions || catalog.omittedBytes != wantOmittedBytes {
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

func tagNameBytes(names []string) uint64 {
	var total uint64
	for _, name := range names {
		total += uint64(len(name))
	}
	return total
}
