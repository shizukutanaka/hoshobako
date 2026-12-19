package ledger

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression tests for the 2026-12-10 input-boundary inventory:
// (1) a UTF-8 BOM — which Windows text editors commonly prepend when
// saving a file — turned an otherwise valid data/backup file into a
// "corrupted" rejection with a misleading reason; (2) Months had no
// upper bound, and past the range time arithmetic can represent the
// computed expiry silently wrapped into the distant past, so a huge
// warranty length showed as long expired.

const bomValidFile = "{\"version\":1,\"items\":[{\"id\":\"a1\",\"name\":\"Blender\",\"category\":\"warranty\",\"purchased\":\"2025-03-10\",\"months\":24,\"created_at\":\"2025-03-10T00:00:00Z\",\"updated_at\":\"2025-03-10T00:00:00Z\"}]}"

func withBOM(s string) []byte {
	return append([]byte{0xEF, 0xBB, 0xBF}, s...)
}

func TestLoadAcceptsBOMPrefixedFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hoshobako.json")
	if err := os.WriteFile(p, withBOM(bomValidFile), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := (&Store{Path: p}).Load()
	if err != nil {
		t.Fatalf("Load rejected a BOM-prefixed valid file: %v", err)
	}
	if len(items) != 1 || items[0].Name != "Blender" {
		t.Fatalf("unexpected items: %+v", items)
	}
}

func TestLoadTreatsBOMOnlyFileAsEmpty(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hoshobako.json")
	if err := os.WriteFile(p, []byte{0xEF, 0xBB, 0xBF}, 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := (&Store{Path: p}).Load()
	if err != nil {
		t.Fatalf("Load rejected a BOM-only file: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected empty ledger, got %+v", items)
	}
}

func TestLoadStillRejectsCorruptContentAfterBOM(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hoshobako.json")
	if err := os.WriteFile(p, withBOM("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Store{Path: p}).Load(); err == nil {
		t.Fatal("Load accepted corrupt content behind a BOM")
	}
}

func TestImportJSONAcceptsBOMPrefixedFile(t *testing.T) {
	items, err := ImportJSON(withBOM(bomValidFile))
	if err != nil {
		t.Fatalf("ImportJSON rejected a BOM-prefixed valid file: %v", err)
	}
	if len(items) != 1 || items[0].ID != "a1" {
		t.Fatalf("unexpected items: %+v", items)
	}
}

func TestImportJSONStillRejectsCorruptContentAfterBOM(t *testing.T) {
	if _, err := ImportJSON(withBOM("{not json")); err == nil {
		t.Fatal("ImportJSON accepted corrupt content behind a BOM")
	}
	if _, err := ImportJSON(withBOM("null")); err == nil {
		t.Fatal("ImportJSON accepted a null document behind a BOM")
	}
}

func TestInvalidUTF8RejectedByLoadAndImportJSON(t *testing.T) {
	raw := []byte(`{"version":1,"items":[{"id":"a1","name":"Bad `)
	raw = append(raw, 0xff)
	raw = append(raw, []byte(` Name","category":"food","expires":"2027-01-01"}]}`)...)

	p := filepath.Join(t.TempDir(), "hoshobako.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Store{Path: p}).Load(); err == nil {
		t.Fatal("Load accepted invalid UTF-8")
	} else if !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("Load error = %q, want a UTF-8 corruption reason", err)
	}
	if _, err := ImportJSON(raw); err == nil {
		t.Fatal("ImportJSON accepted invalid UTF-8")
	} else if !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("ImportJSON error = %q, want a UTF-8 format reason", err)
	}
}

func TestUnpairedUTF16SurrogateEscapeRejectedByLoadAndImportJSON(t *testing.T) {
	cases := map[string]string{
		"lone high surrogate":            `Bad \ud800 Name`,
		"lone low surrogate":             `Bad \udc00 Name`,
		"high surrogate then scalar":     `Bad \ud800A Name`,
		"high surrogate then escape":     `Bad \ud800\n Name`,
		"high surrogate then high again": `Bad \ud800\ud800\udc00 Name`,
	}
	for name, escaped := range cases {
		t.Run(name, func(t *testing.T) {
			raw := []byte(`{"version":1,"items":[{"id":"a1","name":"` + escaped + `","category":"food","expires":"2027-01-01"}]}`)

			p := filepath.Join(t.TempDir(), "hoshobako.json")
			if err := os.WriteFile(p, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := (&Store{Path: p}).Load(); err == nil {
				t.Fatal("Load accepted an unpaired UTF-16 surrogate escape")
			} else if !strings.Contains(err.Error(), "surrogate") {
				t.Fatalf("Load error = %q, want a surrogate corruption reason", err)
			}
			if _, err := ImportJSON(raw); err == nil {
				t.Fatal("ImportJSON accepted an unpaired UTF-16 surrogate escape")
			} else if !strings.Contains(err.Error(), "surrogate") {
				t.Fatalf("ImportJSON error = %q, want a surrogate format reason", err)
			}
		})
	}
}

func TestValidUnicodeEscapesStillLoadAndImport(t *testing.T) {
	cases := []struct {
		name    string
		escaped string
		want    string
	}{
		{"paired surrogate", `Bad \ud800\udc00 Name`, "Bad 𐀀 Name"},
		{"replacement character", `Bad \ufffd Name`, "Bad � Name"},
		{"escaped backslash before u", `Bad \\ud800 Name`, `Bad \ud800 Name`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"version":1,"items":[{"id":"a1","name":"` + tc.escaped + `","category":"food","expires":"2027-01-01"}]}`)
			p := filepath.Join(t.TempDir(), "hoshobako.json")
			if err := os.WriteFile(p, raw, 0o644); err != nil {
				t.Fatal(err)
			}
			loaded, err := (&Store{Path: p}).Load()
			if err != nil {
				t.Fatalf("Load rejected valid Unicode escapes: %v", err)
			}
			imported, err := ImportJSON(raw)
			if err != nil {
				t.Fatalf("ImportJSON rejected valid Unicode escapes: %v", err)
			}
			for label, items := range map[string][]Item{"Load": loaded, "ImportJSON": imported} {
				if len(items) != 1 || items[0].Name != tc.want {
					t.Fatalf("%s returned name %q, want %q", label, items[0].Name, tc.want)
				}
			}
		})
	}
}

func TestValidateRejectsExcessiveMonths(t *testing.T) {
	for _, m := range []int{1201, 100_000, 1_000_000_000_000_000, math.MaxInt64} {
		it := Item{Name: "x", Category: CategoryWarranty, Purchased: "2025-01-01", Months: m}
		err := it.Validate()
		if err == nil {
			t.Errorf("Months=%d: Validate accepted it", m)
		} else if !strings.Contains(err.Error(), "months") {
			t.Errorf("Months=%d: unexpected error %q", m, err)
		}
	}
	// The same rejection must surface through the import path.
	raw := []byte("{\"version\":1,\"items\":[{\"id\":\"a1\",\"name\":\"x\",\"category\":\"warranty\",\"purchased\":\"2025-01-01\",\"months\":9223372036854775807}]}")
	if _, err := ImportJSON(raw); err == nil {
		t.Error("ImportJSON accepted an item with months = MaxInt64")
	}
}

func TestValidateAcceptsBoundaryMonths(t *testing.T) {
	it := Item{Name: "x", Category: CategoryWarranty, Purchased: "2025-01-01", Months: 1200}
	if err := it.Validate(); err != nil {
		t.Fatalf("Months=1200 (100 years) rejected: %v", err)
	}
	exp, ok := it.ExpiryDate()
	if !ok {
		t.Fatal("no expiry computed for Months=1200")
	}
	if exp.Before(time.Date(2125, 1, 1, 0, 0, 0, 0, time.Local)) {
		t.Fatalf("expiry for Months=1200 should be in 2125, got %v", exp)
	}
}
