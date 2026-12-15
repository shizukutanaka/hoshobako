package ledger

import (
	"path/filepath"
	"testing"
	"time"
)

func TestUnreflectedSinceICSExportWithoutExportCountsEverything(t *testing.T) {
	items := []Item{
		{ID: "a", Name: "Milk", Category: CategoryFood, Expires: "2027-01-01"},
		{ID: "b", Name: "Passport", Category: CategoryDocument, Expires: "2030-01-01"},
	}
	if got := UnreflectedSinceICSExport(items, ""); got != len(items) {
		t.Fatalf("UnreflectedSinceICSExport without an export = %d, want %d", got, len(items))
	}
}

func TestUnreflectedSinceICSExportCountsOnlyLaterAdditionsAndRelevantChanges(t *testing.T) {
	exportedAt := "2026-12-15T12:00:00Z"
	before := "2026-12-15T11:59:59Z"
	after := "2026-12-15T12:00:01Z"
	items := []Item{
		{ID: "unchanged", Name: "Milk", Category: CategoryFood, Expires: "2027-01-01", CreatedAt: before},
		{ID: "added", Name: "Bread", Category: CategoryFood, Expires: "2027-01-02", CreatedAt: after},
		{ID: "changed", Name: "Passport", Category: CategoryDocument, Expires: "2030-01-01", CreatedAt: before, CalendarChangedAt: after},
		{ID: "irrelevant", Name: "Washer", Category: CategoryWarranty, Purchased: "2026-01-01", Months: 24, CreatedAt: before},
	}
	if got := UnreflectedSinceICSExport(items, exportedAt); got != 2 {
		t.Fatalf("UnreflectedSinceICSExport = %d, want 2", got)
	}
}

func TestStoreICSExportTimestampAndStalenessLifecycle(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	first, err := s.Add(Item{Name: "Milk", Category: CategoryFood, Expires: "2027-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkICSExported(time.Now()); err != nil {
		t.Fatal(err)
	}
	last, err := s.LastICSExportAt()
	if err != nil {
		t.Fatal(err)
	}
	if last == "" {
		t.Fatal("MarkICSExported did not record a timestamp")
	}
	items, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := UnreflectedSinceICSExport(items, last); got != 0 {
		t.Fatalf("unreflected immediately after export = %d, want 0", got)
	}

	time.Sleep(2 * time.Millisecond)
	second, err := s.Add(Item{Name: "Bread", Category: CategoryFood, Expires: "2027-01-02"})
	if err != nil {
		t.Fatal(err)
	}
	items, err = s.Load()
	if err != nil {
		t.Fatal(err)
	}
	last, err = s.LastICSExportAt()
	if err != nil {
		t.Fatal(err)
	}
	if last == "" {
		t.Fatal("Add did not preserve the ICS export timestamp")
	}
	if got := UnreflectedSinceICSExport(items, last); got != 1 {
		t.Fatalf("unreflected after adding one item = %d, want 1", got)
	}

	if err := s.MarkICSExported(time.Now()); err != nil {
		t.Fatal(err)
	}
	last, err = s.LastICSExportAt()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	first.Expires = "2027-02-01"
	if _, err := s.Update(first); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	second.Price = "¥198"
	if _, err := s.Update(second); err != nil {
		t.Fatal(err)
	}
	items, err = s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := UnreflectedSinceICSExport(items, last); got != 1 {
		t.Fatalf("unreflected after one relevant and one irrelevant change = %d, want 1", got)
	}
}

func TestLegacyLedgerWithoutICSFieldsStillLoads(t *testing.T) {
	s := loadTestStore(t, `{"version":1,"items":[{"id":"old1","name":"Milk","category":"food","expires":"2027-01-01","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}]}`)
	items, err := s.Load()
	if err != nil {
		t.Fatalf("legacy ledger did not load: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("legacy ledger loaded %d items, want 1", len(items))
	}
	last, err := s.LastICSExportAt()
	if err != nil {
		t.Fatal(err)
	}
	if last != "" {
		t.Fatalf("legacy ledger export timestamp = %q, want empty", last)
	}
	if got := UnreflectedSinceICSExport(items, last); got != 1 {
		t.Fatalf("legacy ledger unreflected count = %d, want 1", got)
	}
}

func TestReplaceDropsPreviousICSExportTimestamp(t *testing.T) {
	s := &Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	if _, err := s.Add(Item{Name: "Milk", Category: CategoryFood, Expires: "2027-01-01"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkICSExported(time.Now()); err != nil {
		t.Fatal(err)
	}
	replacement := []Item{{ID: "restored", Name: "Passport", Category: CategoryDocument, Expires: "2030-01-01"}}
	if err := s.Replace(replacement); err != nil {
		t.Fatal(err)
	}
	last, err := s.LastICSExportAt()
	if err != nil {
		t.Fatal(err)
	}
	if last != "" {
		t.Fatalf("Replace preserved export timestamp %q", last)
	}
	items, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := UnreflectedSinceICSExport(items, last); got != 1 {
		t.Fatalf("restored ledger unreflected count = %d, want 1", got)
	}
}
