package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// Every icon the library's list names can be written into a page, and none
// carries what the content security policy would refuse.
func TestEveryIconOfTheLibrary(t *testing.T) {
	list, err := Files.ReadFile("icons/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var listed []struct{ Name, Symbol string }
	if err := json.Unmarshal(list, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 144 || len(IconNames()) != len(listed) {
		t.Fatalf("the list names %d icons and the sprite holds %d", len(listed), len(IconNames()))
	}
	for _, entry := range listed {
		icon, err := Icon(entry.Name)
		if err != nil || entry.Symbol != "desk-"+entry.Name {
			t.Errorf("%s (%s): %v", entry.Name, entry.Symbol, err)
			continue
		}
		drawing := string(icon)
		if strings.Contains(drawing, "style=") || strings.Contains(drawing, "<script") || strings.Contains(drawing, "href") {
			t.Errorf("%s holds what a page may not: %s", entry.Name, drawing)
		}
		if !strings.Contains(drawing, "var(--desk-ink, #122B49)") || !strings.HasSuffix(drawing, "</g></svg>") {
			t.Errorf("%s is not drawn in the theme's ink: %s", entry.Name, drawing)
		}
	}
	if _, err := Icon("no-such-icon"); err == nil {
		t.Error("an icon the library lacks was returned")
	}
}
