package ledger

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Regression tests for the capacity-limit hardening: before these
// bounds existed, Load and ImportJSON accepted a well-formed
// 300,000-item / ~21MB file with no error, and Save would happily
// write a ledger Load could not have read back.

// ledgerJSON builds a well-formed data file with n items.
func ledgerJSON(n int) string {
	var b strings.Builder
	b.WriteString(`{"version":1,"items":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":"i%05d","name":"Item %d","category":"warranty","expires":"2030-01-01","created_at":"2025-01-01T00:00:00Z","updated_at":"2025-01-01T00:00:00Z"}`, i, i)
	}
	b.WriteString(`]}`)
	return b.String()
}

func TestLoadRejectsFileOverMaxDataBytes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hoshobako.json")
	big := `{"version":1,"items":[]}` + strings.Repeat(" ", MaxDataBytes)
	if err := os.WriteFile(p, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := (&Store{Path: p}).Load()
	if err == nil || !strings.Contains(err.Error(), "data file is corrupted") {
		t.Fatalf("Load accepted a %d-byte file: err=%v", len(big), err)
	}
	if !strings.Contains(err.Error(), "10485760") {
		t.Fatalf("error does not name the byte limit: %v", err)
	}
}

func TestLoadRejectsItemCountOverMaxItems(t *testing.T) {
	s := loadTestStore(t, ledgerJSON(MaxItems+1))
	_, err := s.Load()
	if err == nil || !strings.Contains(err.Error(), "data file is corrupted") {
		t.Fatalf("Load accepted %d items: err=%v", MaxItems+1, err)
	}
	if !strings.Contains(err.Error(), "10000") {
		t.Fatalf("error does not name the item limit: %v", err)
	}
}

func TestLoadAcceptsExactlyMaxItems(t *testing.T) {
	s := loadTestStore(t, ledgerJSON(MaxItems))
	items, err := s.Load()
	if err != nil {
		t.Fatalf("Load rejected %d items: %v", MaxItems, err)
	}
	if len(items) != MaxItems {
		t.Fatalf("got %d items, want %d", len(items), MaxItems)
	}
}

func TestImportJSONRejectsInputOverMaxDataBytes(t *testing.T) {
	big := []byte(`{"version":1,"items":[]}` + strings.Repeat(" ", MaxDataBytes))
	_, err := ImportJSON(big)
	if err == nil || !strings.Contains(err.Error(), "not a Hoshobako JSON file") {
		t.Fatalf("ImportJSON accepted a %d-byte input: err=%v", len(big), err)
	}
	if !strings.Contains(err.Error(), "10485760") {
		t.Fatalf("error does not name the byte limit: %v", err)
	}
}

func TestImportJSONRejectsItemCountOverMaxItems(t *testing.T) {
	_, err := ImportJSON([]byte(ledgerJSON(MaxItems + 1)))
	if err == nil || !strings.Contains(err.Error(), "not a Hoshobako JSON file") {
		t.Fatalf("ImportJSON accepted %d items: err=%v", MaxItems+1, err)
	}
	if !strings.Contains(err.Error(), "10000") {
		t.Fatalf("error does not name the item limit: %v", err)
	}
}

func TestImportJSONAcceptsExactlyMaxItems(t *testing.T) {
	items, err := ImportJSON([]byte(ledgerJSON(MaxItems)))
	if err != nil {
		t.Fatalf("ImportJSON rejected %d items: %v", MaxItems, err)
	}
	if len(items) != MaxItems {
		t.Fatalf("got %d items, want %d", len(items), MaxItems)
	}
}

func TestSaveRejectsItemCountOverMaxItems(t *testing.T) {
	items := make([]Item, MaxItems+1)
	for i := range items {
		items[i] = Item{
			ID:        fmt.Sprintf("i%05d", i),
			Name:      fmt.Sprintf("Item %d", i),
			Category:  CategoryWarranty,
			Expires:   "2030-01-01",
			CreatedAt: "2025-01-01T00:00:00Z",
			UpdatedAt: "2025-01-01T00:00:00Z",
		}
	}
	s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	err := s.Save(items)
	if err == nil || !strings.Contains(err.Error(), "10000") {
		t.Fatalf("Save accepted %d items: err=%v", len(items), err)
	}
}
