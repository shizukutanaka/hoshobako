package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadTestStore(t *testing.T, contents string) *Store {
	t.Helper()
	s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	if err := os.WriteFile(s.Path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	return s
}

func requireCorruptedLoad(t *testing.T, contents string) {
	t.Helper()
	_, err := loadTestStore(t, contents).Load()
	if err == nil {
		t.Fatalf("Load(%q) succeeded, want corruption error", contents)
	}
	if !strings.Contains(err.Error(), "data file is corrupted") {
		t.Fatalf("Load(%q) error = %q, want data file corruption error", contents, err)
	}
}

func TestLoadKeepsLegacyEmptyForms(t *testing.T) {
	missing := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	if items, err := missing.Load(); err != nil || len(items) != 0 {
		t.Fatalf("missing file: items=%v err=%v", items, err)
	}
	for name, contents := range map[string]string{
		"zero bytes":       "",
		"version only":     `{"version":1}`,
		"null items field": `{"version":1,"items":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			items, err := loadTestStore(t, contents).Load()
			if err != nil || len(items) != 0 {
				t.Fatalf("items=%v err=%v", items, err)
			}
		})
	}
}

func TestLoadRejectsNullDocument(t *testing.T) {
	requireCorruptedLoad(t, " \n\tnull\n")
}

func TestLoadRejectsInvalidItems(t *testing.T) {
	cases := map[string]string{
		"missing name":     `{"version":1,"items":[{"id":"bad1","category":"food","expires":"2027-01-01"}]}`,
		"unknown category": `{"version":1,"items":[{"id":"bad2","name":"Mystery","category":"bogus","expires":"2027-01-01"}]}`,
		"negative months":  `{"version":1,"items":[{"id":"bad3","name":"Washer","category":"warranty","purchased":"2026-01-01","months":-1}]}`,
		"bad date":         `{"version":1,"items":[{"id":"bad4","name":"Milk","category":"food","expires":"01/01/2027"}]}`,
	}
	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			requireCorruptedLoad(t, contents)
		})
	}
}

func TestLoadRejectsDuplicateIDs(t *testing.T) {
	requireCorruptedLoad(t, `{"version":1,"items":[{"id":"dup","name":"Milk","category":"food","expires":"2027-01-01"},{"id":"dup","name":"Bread","category":"food","expires":"2027-01-02"}]}`)
	requireCorruptedLoad(t, `{"version":1,"items":[{"name":"Milk","category":"food","expires":"2027-01-01"},{"name":"Bread","category":"food","expires":"2027-01-02"}]}`)
}

func TestLoadRejectsEmptyID(t *testing.T) {
	requireCorruptedLoad(t, `{"version":1,"items":[{"id":"","name":"Milk","category":"food","expires":"2027-01-01"}]}`)
	requireCorruptedLoad(t, `{"version":1,"items":[{"name":"Milk","category":"food","expires":"2027-01-01"}]}`)
}

func TestLoadValidFile(t *testing.T) {
	s := loadTestStore(t, `{"version":1,"items":[{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01"}]}`)
	items, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "ok1" || items[0].Name != "Milk" {
		t.Fatalf("Load returned %+v", items)
	}
}

func TestLoadRejectsUnsupportedFormatVersion(t *testing.T) {
	item := `{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01"}`
	cases := []struct {
		name     string
		contents string
		want     string
	}{
		{"version 99", `{"version":99,"items":[` + item + `]}`, "unsupported format version 99"},
		{"version -1", `{"version":-1,"items":[` + item + `]}`, "unsupported format version -1"},
		{"missing version", `{"items":[` + item + `]}`, "unsupported format version 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTestStore(t, tc.contents).Load()
			if err == nil {
				t.Fatalf("Load(%q) succeeded, want corruption error", tc.contents)
			}
			if !strings.Contains(err.Error(), "data file is corrupted") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %q, want corruption error containing %q", err, tc.want)
			}
		})
	}
}

func TestImportJSONRejectsNullDocument(t *testing.T) {
	_, err := ImportJSON([]byte(" \n\tnull\n"))
	if err == nil {
		t.Fatal("ImportJSON accepted a null document")
	}
	if !strings.Contains(err.Error(), "not a Hoshobako JSON file") {
		t.Fatalf("ImportJSON error = %q, want Hoshobako JSON format error", err)
	}
}

func TestImportJSONRejectsUnsupportedFormatVersion(t *testing.T) {
	item := `{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01"}`
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"version 99", `{"version":99,"items":[` + item + `]}`, "unsupported format version 99"},
		{"missing version", `{"items":[` + item + `]}`, "unsupported format version 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ImportJSON([]byte(tc.raw))
			if err == nil {
				t.Fatalf("ImportJSON(%q) succeeded, want format error", tc.raw)
			}
			if !strings.Contains(err.Error(), "not a Hoshobako JSON file") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ImportJSON error = %q, want format error containing %q", err, tc.want)
			}
		})
	}
}

func TestVersion1FileLoadsThroughLoadAndImportJSON(t *testing.T) {
	raw := `{"version":1,"items":[{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01"}]}`
	loaded, err := loadTestStore(t, raw).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	imported, err := ImportJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ImportJSON: %v", err)
	}
	for name, items := range map[string][]Item{"Load": loaded, "ImportJSON": imported} {
		if len(items) != 1 || items[0].ID != "ok1" || items[0].Name != "Milk" {
			t.Fatalf("%s returned %+v", name, items)
		}
	}
}

func TestSaveRejectsItemsLoadWouldRefuse(t *testing.T) {
	valid := Item{ID: "ok1", Name: "Milk", Category: CategoryFood, Expires: "2027-01-01"}
	cases := map[string][]Item{
		"missing name":     {{ID: "x1", Category: CategoryFood, Expires: "2027-01-01"}},
		"unknown category": {{ID: "x2", Name: "Mystery", Category: "bogus", Expires: "2027-01-01"}},
		"negative months":  {{ID: "x3", Name: "Washer", Category: CategoryWarranty, Purchased: "2026-01-01", Months: -1}},
		"bad date":         {{ID: "x4", Name: "Milk", Category: CategoryFood, Expires: "01/01/2027"}},
		"no expiry info":   {{ID: "x5", Name: "Milk", Category: CategoryFood}},
		"empty ID":         {{Name: "Milk", Category: CategoryFood, Expires: "2027-01-01"}},
		"duplicate IDs":    {valid, valid},
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
			if err := s.Save([]Item{valid}); err != nil {
				t.Fatalf("seed Save: %v", err)
			}
			before, err := os.ReadFile(s.Path)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Save(bad); err == nil {
				t.Fatalf("Save(%+v) succeeded, want refusal", bad)
			}
			after, err := os.ReadFile(s.Path)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Fatal("rejected Save modified the data file")
			}
			items, err := s.Load()
			if err != nil {
				t.Fatalf("Load after rejected Save: %v", err)
			}
			if len(items) != 1 || items[0].ID != "ok1" {
				t.Fatalf("Load after rejected Save returned %+v", items)
			}
		})
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	want := []Item{
		{ID: "a1", Name: "Milk", Category: CategoryFood, Expires: "2027-01-01"},
		{ID: "b2", Name: "Washer", Category: CategoryWarranty, Purchased: "2026-01-01", Months: 24},
		{ID: "c3", Name: "Passport", Category: CategoryDocument, Expires: "2030-05-01", Notes: "renew early"},
	}
	if err := s.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("Load returned %d items, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// An empty ledger is writable and readable too.
	if err := s.Save([]Item{}); err != nil {
		t.Fatalf("Save empty: %v", err)
	}
	if items, err := s.Load(); err != nil || len(items) != 0 {
		t.Fatalf("Load after empty Save: items=%v err=%v", items, err)
	}
}

func TestAddAssignsUniqueIDsAndRoundTrips(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		saved, err := s.Add(Item{Name: "Item", Category: CategoryFood, Expires: "2027-01-01"})
		if err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
		if saved.ID == "" {
			t.Fatalf("Add %d assigned an empty ID", i)
		}
		if seen[saved.ID] {
			t.Fatalf("Add %d assigned duplicate ID %q", i, saved.ID)
		}
		seen[saved.ID] = true
	}
	items, err := s.Load()
	if err != nil {
		t.Fatalf("Load after Adds: %v", err)
	}
	if len(items) != 100 {
		t.Fatalf("Load returned %d items, want 100", len(items))
	}
}

func TestImportJSONRejectsDuplicateIDs(t *testing.T) {
	raw := []byte(`{"version":1,"items":[{"id":"dup","name":"Milk","category":"food","expires":"2027-01-01"},{"id":"dup","name":"Bread","category":"food","expires":"2027-01-02"}]}`)
	if _, err := ImportJSON(raw); err == nil {
		t.Fatal("ImportJSON accepted duplicate IDs")
	}
}

func TestPhotoPathRejectedByLoadAndImportJSON(t *testing.T) {
	cases := map[string]string{
		"forward slash": `{"version":1,"items":[{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01","photo":"nested/photo.jpg"}]}`,
		"backslash":     `{"version":1,"items":[{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01","photo":"nested\\photo.jpg"}]}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ImportJSON([]byte(raw)); err == nil {
				t.Fatal("ImportJSON accepted a photo path")
			}
			if _, err := loadTestStore(t, raw).Load(); err == nil {
				t.Fatal("Load accepted a photo path")
			}
		})
	}
}

func TestPlainPhotoFileNameAcceptedByLoadAndImportJSON(t *testing.T) {
	raw := `{"version":1,"items":[{"id":"ok1","name":"Milk","category":"food","expires":"2027-01-01","photo":"abc123.jpg"}]}`
	imported, err := ImportJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ImportJSON rejected a plain photo file name: %v", err)
	}
	loaded, err := loadTestStore(t, raw).Load()
	if err != nil {
		t.Fatalf("Load rejected a plain photo file name: %v", err)
	}
	for name, items := range map[string][]Item{"ImportJSON": imported, "Load": loaded} {
		if len(items) != 1 || items[0].Photo != "abc123.jpg" {
			t.Fatalf("%s returned %+v, want photo abc123.jpg", name, items)
		}
	}
}
