package nativeui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPromptLibraryBrowseSearchAndSelect(t *testing.T) {
	items := []LibraryPrompt{
		{ID: 11, Name: "Mountain study", Text: "misty mountain at dawn", Negative: "text", UsageCount: 3},
		{ID: 12, Name: "Portrait", Text: "studio portrait", UsageCount: 7},
		{ID: 13, Text: "", UsageCount: 1},
	}
	filtered := filterLibraryPrompts(items, "MOUNTAIN")
	if len(filtered) != 1 || filtered[0].ID != 11 {
		t.Fatalf("case-insensitive search = %#v", filtered)
	}
	if got := filterLibraryPrompts(items, "text"); len(got) != 1 || got[0].ID != 11 {
		t.Fatalf("negative-content search = %#v", got)
	}
	if got := filterLibraryPrompts(items, " "); len(got) != 2 || got[0].ID != 11 || got[1].ID != 12 {
		t.Fatalf("whitespace search should match literal spaces like Wails: %#v", got)
	}

	selected := int64(0)
	used := int64(0)
	tester := ui.NewTester(PromptLibrary(PromptLibraryData{Items: items}, PromptLibraryActions{
		Select: func(id int64) { selected = id },
		Use:    func(id int64) { used = id },
	}), float32(900), float32(620))
	assertFound(t, tester, "Prompt library")
	assertFound(t, tester, "Search prompts")
	assertFound(t, tester, "Mountain study")
	assertFound(t, tester, "Portrait")
	assertFound(t, tester, "(Unnamed)")
	assertFound(t, tester, "Select a prompt to inspect it.")
	writeScreenshot(t, "prompt-library-browse", tester.Image())
	if err := tester.Click("Mountain study, 3 uses"); err != nil {
		t.Fatal(err)
	}
	if selected != 11 {
		t.Fatalf("selected id = %d, want 11", selected)
	}
	tester = ui.NewTester(PromptLibrary(PromptLibraryData{Items: items, SelectedID: 11}, PromptLibraryActions{
		Use: func(id int64) { used = id },
	}), float32(900), float32(620))
	assertFound(t, tester, "misty mountain at dawn")
	assertFound(t, tester, "Negative prompt")
	assertFound(t, tester, "Used 3 times")
	if err := tester.Click("Use prompt"); err != nil {
		t.Fatal(err)
	}
	if used != 11 {
		t.Fatalf("used id = %d, want 11", used)
	}
}

func TestPromptLibrarySearchUsesTheActiveLocale(t *testing.T) {
	data := PromptLibraryData{Items: []LibraryPrompt{
		{ID: 31, Name: "Istanbul", Text: "old city"},
		{ID: 32, Name: "Paris", Text: "river"},
	}}
	snapshot := ui.NewSignal(&data)
	publish := func() { next := data; snapshot.Set(&next) }
	actions := PromptLibraryActions{Search: func(query string) { data.Query = query; publish() }}
	tester := ui.NewTester(promptLibraryView(snapshot.Get, actions), float32(700), float32(500))
	tester.SetLocale("tr-TR")
	if err := tester.Click("Search prompts"); err != nil {
		t.Fatal(err)
	}
	tester.Type("ı")
	tester.Frame()
	assertFound(t, tester, "Istanbul")
	if tester.HasText("Paris") || tester.HasText("No prompts match your search.") {
		t.Fatalf("Turkish-locale search results = %q", tester.Texts())
	}
	if got := filterLibraryPromptsLocale(data.Items, "ı", "en-US"); len(got) != 0 {
		t.Fatalf("English-locale search = %#v, want no match", got)
	}
}

func TestPromptLibrarySelectionHidesAndReturnsWithSearch(t *testing.T) {
	data := PromptLibraryData{Items: []LibraryPrompt{
		{ID: 41, Name: "Mountain", Text: "misty peaks"},
		{ID: 42, Name: "Portrait", Text: "studio light"},
	}, SelectedID: 41}
	snapshot := ui.NewSignal(&data)
	publish := func() { next := data; snapshot.Set(&next) }
	actions := PromptLibraryActions{
		Search: func(query string) { data.Query = query; publish() },
		Select: func(id int64) { data.SelectedID = id; publish() },
	}
	tester := ui.NewTester(promptLibraryView(snapshot.Get, actions), float32(800), float32(560))
	assertFound(t, tester, "misty peaks")
	if err := tester.Click("Search prompts"); err != nil {
		t.Fatal(err)
	}
	tester.Type("Portrait")
	tester.Frame()
	assertFound(t, tester, "Select a prompt to inspect it.")
	if tester.HasText("misty peaks") || data.SelectedID != 41 {
		t.Fatalf("search should hide details without clearing selection: selected=%d texts=%q", data.SelectedID, tester.Texts())
	}
	actions.Search("")
	tester.Frame()
	assertFound(t, tester, "misty peaks")
	if data.SelectedID != 41 {
		t.Fatalf("clearing search lost selected prompt: %d", data.SelectedID)
	}
}

func TestLibraryPromptNameUsesJavaScriptUTF16SliceLength(t *testing.T) {
	if got, want := libraryPromptName(LibraryPrompt{Text: strings.Repeat("a", 79) + "😀tail"}), strings.Repeat("a", 79)+"�"; got != want {
		t.Fatalf("truncated prompt name = %q, want JS UTF-16 slice result %q", got, want)
	}
	fortyEmoji := strings.Repeat("😀", 40)
	if got := libraryPromptName(LibraryPrompt{Text: fortyEmoji + "tail"}); got != fortyEmoji {
		t.Fatalf("80 UTF-16 units = %q, want 40 emoji", got)
	}
}

func TestPromptLibraryControlledTypingAndKeyboardSelection(t *testing.T) {
	data := PromptLibraryData{Items: []LibraryPrompt{
		{ID: 21, Name: "Mountain", Text: "misty peaks"},
		{ID: 22, Name: "Portrait", Text: "studio light"},
	}}
	searched, selected := "", int64(0)
	snapshot := ui.NewSignal(&data)
	publish := func() { next := data; snapshot.Set(&next) }
	actions := PromptLibraryActions{
		Search: func(query string) { searched = query; data.Query = query; publish() },
		Select: func(id int64) { selected = id; data.SelectedID = id; publish() },
	}
	view := promptLibraryView(snapshot.Get, actions)
	tester := ui.NewTester(view, float32(800), float32(560))
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Search prompts") {
		t.Fatal("Tab did not focus the required search input")
	}
	tester.Type("Portrait")
	tester.Frame()
	if searched != "Portrait" {
		t.Fatalf("search callback query = %q, want Portrait", searched)
	}
	assertFound(t, tester, "Portrait")
	if tester.HasText("Mountain") {
		t.Fatal("controlled rerender did not apply the updated search query")
	}
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("Portrait, 0 uses") {
		t.Fatal("Tab did not move focus from search to the filtered prompt")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if selected != 22 {
		t.Fatalf("keyboard selection id = %d, want 22", selected)
	}
	assertFound(t, tester, "studio light")
}

func TestPromptLibraryLoadingEmptyAndErrorStates(t *testing.T) {
	loading := ui.NewTester(PromptLibrary(PromptLibraryData{Loading: true}, PromptLibraryActions{}), float32(700), float32(500))
	assertFound(t, loading, "Loading prompts…")
	noResults := ui.NewTester(PromptLibrary(PromptLibraryData{Items: []LibraryPrompt{{ID: 1, Name: "One"}}, Query: "missing"}, PromptLibraryActions{}), float32(700), float32(500))
	assertFound(t, noResults, "No prompts match your search.")
	empty := ui.NewTester(PromptLibrary(PromptLibraryData{}, PromptLibraryActions{}), float32(700), float32(500))
	assertFound(t, empty, "No saved prompts yet.")

	retried := false
	errorView := ui.NewTester(PromptLibrary(PromptLibraryData{Error: "Library unavailable"}, PromptLibraryActions{
		Retry: func() { retried = true },
	}), float32(700), float32(500))
	assertFound(t, errorView, "Library unavailable")
	if err := errorView.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	if !retried {
		t.Fatal("Retry did not invoke its injected callback")
	}

	noActionsData := PromptLibraryData{Items: []LibraryPrompt{{ID: 1, Text: "sample"}}}
	noActionsView := func() { PromptLibrary(noActionsData, PromptLibraryActions{})() }
	noActions := ui.NewTester(noActionsView, float32(700), float32(500))
	assertFound(t, noActions, "Search prompts")
	for range 8 {
		noActions.Key(0, ui.KeyTab)
		if noActions.Focused("Search prompts") || noActions.Focused("sample, 0 uses") {
			t.Fatal("Search and Select controls must stay out of keyboard focus order without callbacks")
		}
	}
	if noActions.HasText("Use prompt") {
		t.Fatal("Use prompt must be omitted outside attach mode")
	}
	if err := noActions.Click("Search prompts"); err != nil {
		t.Fatal(err)
	}
	noActions.Type("missing")
	noActions.Frame()
	if !noActions.HasText("sample") || noActions.HasText("No prompts match your search.") {
		t.Fatal("typing into a disabled search control changed the controlled view")
	}
	if err := noActions.Click("sample, 0 uses"); err != nil {
		t.Fatal(err)
	}
	if !noActions.HasText("Select a prompt to inspect it.") {
		t.Fatal("clicking a disabled selection control changed the preview")
	}
	noRetry := ui.NewTester(PromptLibrary(PromptLibraryData{Error: "Unavailable"}, PromptLibraryActions{}), float32(700), float32(500))
	assertFound(t, noRetry, "Retry")
	noRetry.Key(0, ui.KeyTab)
	if noRetry.Focused("Retry") {
		t.Fatal("Retry must not be focusable without a Retry callback")
	}
}

func TestPromptLibrarySelectionWithoutAttachAction(t *testing.T) {
	data := PromptLibraryData{Items: []LibraryPrompt{{ID: 41, Name: "Reusable", Text: "sample prompt"}}}
	selected := int64(0)
	snapshot := ui.NewSignal(&data)
	publish := func() { next := data; snapshot.Set(&next) }
	actions := PromptLibraryActions{
		Select: func(id int64) { selected = id; data.SelectedID = id; publish() },
	}
	view := promptLibraryView(snapshot.Get, actions)
	tester := ui.NewTester(view, float32(700), float32(500))
	if err := tester.Click("Reusable, 0 uses"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if selected != 41 {
		t.Fatalf("selected id = %d, want 41", selected)
	}
	assertFound(t, tester, "sample prompt")
	if tester.HasText("Use prompt") {
		t.Fatal("Use prompt must be omitted when attach mode is unavailable")
	}
}

func TestPromptLibraryShortNarrowWindowKeepsUseReachable(t *testing.T) {
	used := int64(0)
	searched, selected := false, false
	tester := ui.NewTester(PromptLibrary(PromptLibraryData{
		Items:      []LibraryPrompt{{ID: 51, Name: "Short window", Text: "sample"}},
		SelectedID: 51,
	}, PromptLibraryActions{
		Search: func(string) { searched = true },
		Select: func(int64) { selected = true },
		Use:    func(id int64) { used = id },
	}), float32(320), float32(280))
	window := ui.Rect{X: 0, Y: 0, W: 320, H: 280}
	outerViewport, found := tester.Find("Prompt library viewport")
	if !found {
		t.Fatal("short narrow window did not render the outer scroll viewport")
	}
	_, found = tester.Find("Prompt details")
	if !found {
		t.Fatal("short narrow window did not render prompt details")
	}
	_, found = tester.Find("Use prompt action")
	if !found {
		t.Fatal("short narrow window did not render the attach action")
	}
	for tab := 0; tab < 12 && !tester.Focused("Use prompt action"); tab++ {
		tester.Key(0, ui.KeyTab)
	}
	if !tester.Focused("Use prompt action") {
		t.Fatal("Tab navigation could not reach Use prompt in the short narrow window")
	}
	action, found := tester.Find("Use prompt action")
	outerViewportAfterFocus, outerFound := tester.Find("Prompt library viewport")
	detailAfterFocus, detailFound := tester.Find("Prompt details")
	if !found || !outerFound || !detailFound || outerViewportAfterFocus != outerViewport ||
		!containsRect(window, outerViewportAfterFocus) || !containsRect(outerViewportAfterFocus, detailAfterFocus) ||
		!containsRect(window, action) || !containsRect(outerViewportAfterFocus, action) || !containsRect(detailAfterFocus, action) {
		t.Fatalf("keyboard-focused Use bounds %#v escape window/scroll clips: window=%#v outer=%#v detail=%#v", action, window, outerViewportAfterFocus, detailAfterFocus)
	}
	tester.Key(0, ui.KeyEnter)
	if used != 51 {
		t.Fatalf("keyboard-activated Use callback id = %d, want 51", used)
	}
	if searched || selected {
		t.Fatalf("unexpected callbacks during keyboard navigation: search=%v select=%v", searched, selected)
	}
}

func TestPromptLibraryScrollEventsKeepUseKeyboardAvailable(t *testing.T) {
	prompt := strings.Repeat("a naturally wrapping prompt body with enough words for several lines ", 8)
	negative := strings.Repeat("a naturally wrapping negative body with enough words for several lines ", 8)
	items := []LibraryPrompt{{ID: 61, Name: "Scrollable prompt", Text: prompt, Negative: negative}}
	for _, size := range [][2]int{{320, 280}, {360, 420}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/dark=%v", size[0], size[1], dark), func(t *testing.T) {
				used := int64(0)
				tester := ui.NewTester(PromptLibrary(PromptLibraryData{Items: items, SelectedID: 61}, PromptLibraryActions{
					Search: func(string) {},
					Select: func(int64) {},
					Use:    func(id int64) { used = id },
				}), float32(size[0]), float32(size[1]))
				tester.SetDark(dark)
				tester.Frame()

				// Send scroll input to the outer viewport, then to the inner detail
				// viewport when it is present. These are event smoke checks only;
				// they do not claim to prove visible text or scroll position.
				if _, ok := tester.Find("Prompt library viewport"); ok {
					for range 3 {
						tester.Scroll(ui.Point{X: float32(size[0] - 4), Y: float32(size[1] - 4)}, 0, 120)
						tester.Frame()
					}
				}
				if inner, ok := tester.Find("Prompt content"); ok {
					for range 3 {
						tester.Scroll(ui.Point{X: inner.X + inner.W/2, Y: inner.Y + inner.H/2}, 0, 120)
						tester.Frame()
						inner, _ = tester.Find("Prompt content")
					}
				}

				for tab := 0; tab < 16 && !tester.Focused("Use prompt action"); tab++ {
					tester.Key(0, ui.KeyTab)
				}
				if !tester.Focused("Use prompt action") {
					t.Fatal("keyboard navigation did not reach Use prompt after scroll events")
				}
				tester.Key(0, ui.KeyEnter)
				if used != 61 {
					t.Fatalf("keyboard activation invoked Use with id %d, want 61", used)
				}
			})
		}
	}
}

func containsRect(outer, inner ui.Rect) bool {
	return inner.X >= outer.X && inner.Y >= outer.Y &&
		inner.X+inner.W <= outer.X+outer.W && inner.Y+inner.H <= outer.Y+outer.H
}
