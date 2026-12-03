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

func TestImportJSONRejectsDuplicateIDs(t *testing.T) {
	raw := []byte(`{"version":1,"items":[{"id":"dup","name":"Milk","category":"food","expires":"2027-01-01"},{"id":"dup","name":"Bread","category":"food","expires":"2027-01-02"}]}`)
	if _, err := ImportJSON(raw); err == nil {
		t.Fatal("ImportJSON accepted duplicate IDs")
	}
}
