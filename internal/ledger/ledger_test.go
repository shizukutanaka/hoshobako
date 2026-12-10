package ledger

import (
	"bytes"
	"encoding/csv"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := ParseDate(s)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", s, err)
	}
	return d
}

func TestExpiryFromPurchasePlusMonths(t *testing.T) {
	it := Item{Name: "Fridge", Category: CategoryWarranty, Purchased: "2025-03-15", Months: 12}
	exp, ok := it.ExpiryDate()
	if !ok {
		t.Fatal("expected an expiry date")
	}
	if got := exp.Format(dateLayout); got != "2026-03-15" {
		t.Fatalf("expiry = %s, want 2026-03-15", got)
	}
}

func TestExplicitExpiryWins(t *testing.T) {
	it := Item{Name: "Passport", Category: CategoryDocument, Purchased: "2020-01-01", Months: 120, Expires: "2030-06-30"}
	exp, _ := it.ExpiryDate()
	if got := exp.Format(dateLayout); got != "2030-06-30" {
		t.Fatalf("expiry = %s, want 2030-06-30", got)
	}
}

func TestStatusBoundaries(t *testing.T) {
	now := mustDate(t, "2026-11-22")
	cases := []struct {
		expires string
		want    Status
	}{
		{"2026-11-21", StatusExpired},
		{"2026-11-22", StatusExpiring}, // today counts as expiring, not expired
		{"2026-12-22", StatusExpiring}, // exactly 30 days
		{"2026-12-23", StatusOK},
	}
	for _, c := range cases {
		it := Item{Name: "x", Category: CategoryOther, Expires: c.expires}
		st, _, ok := it.StatusAt(now, 30)
		if !ok || st != c.want {
			t.Errorf("expires %s: status = %s, want %s", c.expires, st, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	bad := []Item{
		{Category: CategoryWarranty, Expires: "2030-01-01"},                          // no name
		{Name: "x", Category: "bogus", Expires: "2030-01-01"},                        // bad category
		{Name: "x", Category: CategoryOther, Expires: "30/01/2030"},                  // bad date
		{Name: "x", Category: CategoryOther},                                         // no date at all
		{Name: "x", Category: CategoryWarranty, Months: 12},                          // months without purchase
		{Name: "x", Category: CategoryWarranty, Purchased: "2025-01-01", Months: -1}, // negative months
	}
	for i, it := range bad {
		if err := it.Validate(); err == nil {
			t.Errorf("case %d: expected a validation error, got nil", i)
		}
	}
	good := Item{Name: "x", Category: CategoryWarranty, Purchased: "2025-01-01", Months: 24}
	if err := good.Validate(); err != nil {
		t.Errorf("valid item rejected: %v", err)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Path: dir + "/hoshobako.json"}
	if err := os.MkdirAll(s.PhotosDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	added, err := s.Add(Item{Name: "Washer", Category: CategoryWarranty, Purchased: "2026-01-10", Months: 24, Store: "Denkiya"})
	if err != nil {
		t.Fatal(err)
	}
	if added.ID == "" {
		t.Fatal("Add did not assign an ID")
	}
	items, err := s.Load()
	if err != nil || len(items) != 1 {
		t.Fatalf("Load = %v items, err %v", len(items), err)
	}
	added.Name = "Washer DX"
	if _, err := s.Update(added); err != nil {
		t.Fatal(err)
	}
	got, ok, _ := s.Get(added.ID)
	if !ok || got.Name != "Washer DX" {
		t.Fatalf("Get after Update = %+v", got)
	}
	if err := s.Delete(added.ID); err != nil {
		t.Fatal(err)
	}
	items, _ = s.Load()
	if len(items) != 0 {
		t.Fatalf("after Delete: %d items remain", len(items))
	}
}

func TestImportExportRoundTrip(t *testing.T) {
	items := []Item{
		{ID: "abc123", Name: "A", Category: CategoryFood, Expires: "2026-12-01"},
		{ID: "def456", Name: "B", Category: CategoryWarranty, Purchased: "2025-05-05", Months: 36},
	}
	raw, err := ExportJSON(items)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ImportJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 2 || back[0].Name != "A" || back[1].Name != "B" {
		t.Fatalf("round trip mismatch: %+v", back)
	}
	if _, err := ImportJSON([]byte("{not json")); err == nil {
		t.Fatal("corrupt JSON accepted")
	}
}

func TestCSVAndICS(t *testing.T) {
	items := []Item{{ID: "x1", Name: "Milk, fresh", Category: CategoryFood, Expires: "2026-11-25"}}
	csvRaw, err := ExportCSV(items)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(csvRaw), "\"Milk, fresh\"") {
		t.Fatalf("CSV quoting broken: %s", csvRaw)
	}
	ics := string(ExportICS(items, mustDate(t, "2026-11-22")))
	for _, want := range []string{"BEGIN:VCALENDAR", "DTSTART;VALUE=DATE:20261125", "Expires: Milk\\, fresh", "TRIGGER:-P30D", "END:VCALENDAR"} {
		if !strings.Contains(ics, want) {
			t.Errorf("ICS missing %q", want)
		}
	}
}

func TestCSVRoundTripEscaping(t *testing.T) {
	items := []Item{
		{ID: "b1", Name: "Blender", Category: CategoryWarranty, Store: "Denkiya", Model: "BL-500", Price: "¥12,800", Purchased: "2025-03-10", Months: 24, Notes: "kitchen"},
		{ID: "m1", Name: "Milk, fresh", Category: CategoryFood, Store: "Corner \"Mart\"", Expires: "2026-11-25", Notes: "use soon"},
		{ID: "p1", Name: "Passport", Category: CategoryDocument, Store: "City Hall", Expires: "2030-06-30", Notes: "renew early"},
	}
	raw, err := ExportCSV(items)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\"Milk, fresh\"", "\"Corner \"\"Mart\"\"\"", "\"¥12,800\""} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("CSV missing escaped field %s in %q", want, raw)
		}
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"name", "category", "store", "model", "price", "purchased", "warranty_months", "expires", "notes"},
		{"Milk, fresh", "food", "Corner \"Mart\"", "", "", "", "", "2026-11-25", "use soon"},
		{"Blender", "warranty", "Denkiya", "BL-500", "¥12,800", "2025-03-10", "24", "2027-03-10", "kitchen"},
		{"Passport", "document", "City Hall", "", "", "", "", "2030-06-30", "renew early"},
	}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("CSV round trip mismatch:\ngot  %#v\nwant %#v", records, want)
	}
}

func TestDueOrdering(t *testing.T) {
	now := mustDate(t, "2026-11-22")
	items := []Item{
		{Name: "later", Category: CategoryOther, Expires: "2027-06-01"},
		{Name: "soon", Category: CategoryOther, Expires: "2026-11-30"},
		{Name: "gone", Category: CategoryOther, Expires: "2026-11-01"},
		{Name: "nodate", Category: CategoryOther, Purchased: "2026-01-01"}, // no months, no expires: invalid in practice; ExpiryDate false
	}
	due := Due(items, now, 30)
	if len(due) != 2 {
		t.Fatalf("Due returned %d items, want 2", len(due))
	}
	if due[0].Name != "gone" || due[1].Name != "soon" {
		t.Fatalf("Due order = %s, %s; want gone, soon", due[0].Name, due[1].Name)
	}
}

func TestExportICSNoCRInjection(t *testing.T) {
	items := []Item{{
		ID: "abc123\r\nX-FORGED: 1", Name: "Warranty\r\nSUMMARY: forged", Category: CategoryWarranty,
		Store: "Shop\rBranch", Notes: "line1\rline2", Expires: "2027-01-15",
	}}
	ics := string(ExportICS(items, mustDate(t, "2026-11-22")))
	// Every CR in the output must be part of a CRLF line ending.
	for i := 0; i < len(ics); i++ {
		if ics[i] == '\r' && (i+1 >= len(ics) || ics[i+1] != '\n') {
			t.Fatalf("bare CR at offset %d in ICS output: %q", i, ics)
		}
	}
	if strings.Contains(ics, "\r\nSUMMARY: forged") {
		t.Fatalf("injected SUMMARY line present: %q", ics)
	}
}

func TestExportCSVNeutralizesFormulaLikeCells(t *testing.T) {
	items := []Item{
		{ID: "f1", Name: "=2+5+cmd|' /C calc'!A0", Category: CategoryOther, Store: "+SUM(A1:A9)", Model: "-2+3", Price: "@SUM(1+1)", Notes: "  =HYPERLINK(\"http://example.invalid\")"},
		{ID: "n1", Name: "Blender", Category: CategoryWarranty, Store: "Denkiya", Price: "¥12,800", Notes: "kitchen"},
	}
	raw, err := ExportCSV(items)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var formulaRow, normalRow []string
	for _, r := range records[1:] {
		if strings.HasSuffix(r[0], "calc'!A0") || r[0] == "Blender" {
			if r[0] == "Blender" {
				normalRow = r
			} else {
				formulaRow = r
			}
		}
	}
	if formulaRow == nil || normalRow == nil {
		t.Fatalf("rows not found in CSV: %q", raw)
	}
	for i, cell := range formulaRow {
		if i == 1 || i == 5 || i == 6 || i == 7 {
			continue // category, purchased, months, expires are not free-form
		}
		if !strings.HasPrefix(cell, "'") {
			t.Errorf("formula-like cell %d = %q, want apostrophe-prefixed", i, cell)
		}
	}
	if normalRow[0] != "Blender" || normalRow[2] != "Denkiya" || normalRow[4] != "¥12,800" || normalRow[8] != "kitchen" {
		t.Errorf("normal row was altered: %v", normalRow)
	}
}

func TestExportCSVNeutralizesFullWidthAndNewlineFormulas(t *testing.T) {
	// Same standard as HataBan's CSV export: Japanese spreadsheet
	// locales may treat the full-width forms ＝ ＋ － ＠ as formula
	// starters too, and a leading newline must not hide a formula
	// character from the check.
	items := []Item{
		{ID: "f2", Name: "＝SUM(A1:A2)", Category: CategoryOther, Store: "＋SUM(A1:A2)", Model: "－2+3", Price: "＠SUM(1+1)", Notes: "\n=HYPERLINK(\"http://example.invalid\")"},
		{ID: "f3", Name: " ＝SUM(A1:A2)", Category: CategoryOther},
		{ID: "n2", Name: "掃除機", Category: CategoryWarranty, Store: "A＝B電気", Notes: "通常のメモ"},
	}
	raw, err := ExportCSV(items)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var fullWidthRow, spacedRow, normalRow []string
	for _, r := range records[1:] {
		switch {
		case strings.Contains(r[0], "掃除機"):
			normalRow = r
		case strings.Contains(r[0], " ＝"):
			spacedRow = r
		default:
			fullWidthRow = r
		}
	}
	if fullWidthRow == nil || spacedRow == nil || normalRow == nil {
		t.Fatalf("rows not found in CSV: %q", raw)
	}
	for i, cell := range fullWidthRow {
		if i == 1 || i == 5 || i == 6 || i == 7 {
			continue // category, purchased, months, expires are not free-form
		}
		if cell == "" {
			continue
		}
		if !strings.HasPrefix(cell, "'") {
			t.Errorf("full-width/newline formula-like cell %d = %q, want apostrophe-prefixed", i, cell)
		}
	}
	if !strings.HasPrefix(spacedRow[0], "'") {
		t.Errorf("space + full-width formula cell = %q, want apostrophe-prefixed", spacedRow[0])
	}
	if normalRow[0] != "掃除機" || normalRow[2] != "A＝B電気" || normalRow[8] != "通常のメモ" {
		t.Errorf("normal row was altered: %v", normalRow)
	}
}

func TestValidatePhotoMustBePlainFileName(t *testing.T) {
	base := Item{Name: "x", Category: CategoryWarranty, Expires: "2030-01-01"}
	badPhotos := map[string]string{
		"forward slash": "nested/photo.jpg",
		"backslash":     `nested\photo.jpg`,
		"dot":           ".",
		"dot dot":       "..",
		"absolute":      "/tmp/photo.jpg",
	}
	for name, photo := range badPhotos {
		t.Run(name, func(t *testing.T) {
			it := base
			it.Photo = photo
			err := it.Validate()
			if err == nil {
				t.Fatalf("Validate accepted photo %q", photo)
			}
			if !strings.Contains(err.Error(), "photo") {
				t.Fatalf("Validate error = %q, want a photo-specific reason", err)
			}
		})
	}
	it := base
	it.Photo = "abc123.jpg"
	if err := it.Validate(); err != nil {
		t.Fatalf("Validate rejected a plain photo file name: %v", err)
	}
}
