package store

import (
	"fmt"
	"slices"
	"testing"
)

func TestTheNamesATabletSuggests(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	suggested := func(site string) []string {
		t.Helper()
		names, err := f.Suggestions(ctx, site)
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	host := func(name string, disabled bool, sites ...string) {
		t.Helper()
		u, err := f.CreateLocalUser(ctx, name, "Host "+name, RoleHost, "hash", t0)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.SetUserSites(ctx, u.ID, sites); err != nil {
			t.Fatal(err)
		}
		if err := f.SetUserDisabled(ctx, u.ID, disabled); err != nil {
			t.Fatal(err)
		}
	}
	if got := suggested("NYC"); len(got) != 0 {
		t.Errorf("suggested before anything is known: %v", got)
	}

	// The directory's people of a site, and the enabled Hosts assigned to
	// it: each once, by name whatever its case. An Administrator is no
	// suggestion, and neither is a Host of another site or a disabled one.
	if err := f.SetDirectoryPeople(ctx, "NYC", []string{"Grace Hopper", "alan Turing", "Grace Hopper", "", "Host here"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetDirectoryPeople(ctx, "STL", []string{"Katherine Johnson"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.CreateLocalUser(ctx, "boss", "The boss", RoleAdministrator, "hash", t0); err != nil {
		t.Fatal(err)
	}
	host("here", false, "NYC")
	host("both", false, "NYC", "STL")
	host("there", false, "STL")
	host("gone", true, "NYC")
	if got, want := suggested("NYC"), []string{"alan Turing", "Grace Hopper", "Host both", "Host here"}; !slices.Equal(got, want) {
		t.Errorf("NYC suggests %v, want %v", got, want)
	}
	if got, want := suggested("STL"), []string{"Host both", "Host there", "Katherine Johnson"}; !slices.Equal(got, want) {
		t.Errorf("STL suggests %v, want %v", got, want)
	}

	// A read replaces what the last one found, at that site alone.
	if err := f.SetDirectoryPeople(ctx, "NYC", []string{"Ada Lovelace"}); err != nil {
		t.Fatal(err)
	}
	if got, want := suggested("NYC"), []string{"Ada Lovelace", "Host both", "Host here"}; !slices.Equal(got, want) {
		t.Errorf("after the next read NYC suggests %v, want %v", got, want)
	}
	if err := f.SetDirectoryPeople(ctx, "NYC", nil); err != nil {
		t.Fatal(err)
	}
	if got, want := suggested("NYC"), []string{"Host both", "Host here"}; !slices.Equal(got, want) {
		t.Errorf("with no group NYC suggests %v, want %v", got, want)
	}
	if got := suggested("STL"); len(got) != 3 {
		t.Errorf("STL after NYC's reads: %v", got)
	}

	// A thousand at most, however many there are.
	var many []string
	for i := range MaxSuggested + 5 {
		many = append(many, fmt.Sprintf("Person %04d", i))
	}
	if err := f.SetDirectoryPeople(ctx, "NYC", many); err != nil {
		t.Fatal(err)
	}
	if got := suggested("NYC"); len(got) != MaxSuggested {
		t.Errorf("%d names suggested", len(got))
	}
}
