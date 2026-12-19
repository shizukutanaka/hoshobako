package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"hoshobako/internal/ledger"
)

func buildHoshobako(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "hoshobako")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", exe, ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return exe
}

func TestCLIExportDefaultsToCSV(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}
	if err := os.MkdirAll(st.PhotosDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	entries := []ledger.Item{
		{Name: "Blender", Category: ledger.CategoryWarranty, Store: "Denkiya", Purchased: "2025-03-10", Months: 24},
		{Name: "Milk, fresh", Category: ledger.CategoryFood, Store: "Corner \"Mart\"", Expires: "2026-11-25"},
		{Name: "Passport", Category: ledger.CategoryDocument, Expires: "2030-06-30"},
	}
	for _, it := range entries {
		if _, err := st.Add(it); err != nil {
			t.Fatal(err)
		}
	}

	exe := buildHoshobako(t)
	run := func(args ...string) (string, string, error) {
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "HOSHOBAKO_DATA_DIR="+dataDir)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	stdout, stderr, err := run("export")
	if err != nil {
		t.Fatalf("export: %v\n%s", err, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != len(entries)+1 {
		t.Fatalf("stdout has %d lines, want header plus %d entries:\n%s", len(lines), len(entries), stdout)
	}
	if lines[0] != "name,category,store,model,price,purchased,warranty_months,expires,notes" {
		t.Fatalf("CSV header = %q", lines[0])
	}
	for _, want := range []string{"\"Milk, fresh\"", "\"Corner \"\"Mart\"\"\"", "Blender", "Passport"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}

	outPath := filepath.Join(t.TempDir(), "ledger.csv")
	fileStdout, stderr, err := run("export", outPath)
	if err != nil {
		t.Fatalf("export to file: %v\n%s", err, stderr)
	}
	if fileStdout != "" {
		t.Fatalf("export to file wrote to stdout: %q", fileStdout)
	}
	fileRaw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(fileRaw) != stdout {
		t.Fatalf("file output does not match stdout:\nfile:\n%s\nstdout:\n%s", fileRaw, stdout)
	}

	explicit, stderr, err := run("export", "csv")
	if err != nil {
		t.Fatalf("export csv: %v\n%s", err, stderr)
	}
	if explicit != stdout {
		t.Fatalf("explicit CSV output differs from default:\nexplicit:\n%s\ndefault:\n%s", explicit, stdout)
	}
}

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	s := &server{store: &ledger.Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}}
	return s.routes()
}

func doReq(t *testing.T, h http.Handler, method, path, host, origin, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func importBody(t *testing.T, items []ledger.Item) string {
	t.Helper()
	raw, err := ledger.ExportJSON(items)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestWebImportBacksUpExistingLedger(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}
	oldItems := []ledger.Item{
		{ID: "old1", Name: "Old blender", Category: ledger.CategoryWarranty, Purchased: "2025-01-10", Months: 24},
	}
	if err := st.Save(oldItems); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(st.Path)
	if err != nil {
		t.Fatal(err)
	}

	newItems := []ledger.Item{
		{ID: "new1", Name: "New passport", Category: ledger.CategoryDocument, Expires: "2030-01-01"},
	}
	h := (&server{store: st}).routes()
	rec := doReq(t, h, "POST", "/api/import", "127.0.0.1:8771", "", importBody(t, newItems))
	if rec.Code != 200 {
		t.Fatalf("got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Imported int    `json:"imported"`
		Backup   string `json:"backup"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Imported != len(newItems) {
		t.Fatalf("imported = %d, want %d", resp.Imported, len(newItems))
	}
	if !strings.HasPrefix(resp.Backup, "backup-before-import-") || !strings.HasSuffix(resp.Backup, ".json") {
		t.Fatalf("backup name = %q", resp.Backup)
	}
	backupRaw, err := os.ReadFile(filepath.Join(dataDir, resp.Backup))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(backupRaw, before) {
		t.Fatalf("backup does not match previous ledger:\nbackup:\n%s\nprevious:\n%s", backupRaw, before)
	}
	got, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(newItems) || got[0].ID != newItems[0].ID {
		t.Fatalf("ledger after import = %+v, want %+v", got, newItems)
	}
}

func TestWebImportIntoEmptyLedgerHasNoBackup(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}
	items := []ledger.Item{
		{ID: "new1", Name: "New passport", Category: ledger.CategoryDocument, Expires: "2030-01-01"},
	}
	h := (&server{store: st}).routes()
	rec := doReq(t, h, "POST", "/api/import", "127.0.0.1:8771", "", importBody(t, items))
	if rec.Code != 200 {
		t.Fatalf("got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Imported int    `json:"imported"`
		Backup   string `json:"backup"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Imported != len(items) {
		t.Fatalf("imported = %d, want %d", resp.Imported, len(items))
	}
	if resp.Backup != "" {
		t.Fatalf("backup = %q, want empty", resp.Backup)
	}
	if strings.Contains(rec.Body.String(), `"backup"`) {
		t.Fatalf("empty-ledger response included a backup key: %s", rec.Body.String())
	}
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "backup-before-import-") {
			t.Fatalf("unexpected backup created: %s", entry.Name())
		}
	}
}

func TestWebImportUploadsOriginalFileBytes(t *testing.T) {
	if !bytes.Contains(indexHTML, []byte("body: await f.arrayBuffer()")) {
		t.Fatal("web import does not upload the original file bytes")
	}
	if bytes.Contains(indexHTML, []byte("body: await f.text()")) {
		t.Fatal("web import UTF-8-decodes the backup before upload, replacing invalid bytes")
	}
}

func TestWebLanguageStorageAccessIsGuarded(t *testing.T) {
	guardedGet := []byte("function storageGet(key){\n  try { return localStorage.getItem(key); } catch(e) { return null; }\n}")
	guardedSet := []byte("function storageSet(key, value){\n  try { localStorage.setItem(key, value); } catch(e) {}\n}")
	for name, want := range map[string][]byte{
		"guarded storage read":  guardedGet,
		"guarded storage write": guardedSet,
		"initial language read": []byte("let lang = storageGet(\"hoshobako-lang\")"),
		"language change write": []byte("storageSet(\"hoshobako-lang\", lang)"),
	} {
		if !bytes.Contains(indexHTML, want) {
			t.Errorf("web UI is missing %s", name)
		}
	}
	for name, unwanted := range map[string][]byte{
		"unguarded initial language read": []byte("let lang = localStorage.getItem("),
		"unguarded language change write": []byte("localStorage.setItem(\"hoshobako-lang\", lang)"),
	} {
		if bytes.Contains(indexHTML, unwanted) {
			t.Errorf("web UI still contains %s", name)
		}
	}
}

func TestWriteEndpointsRejectInvalidUTF8(t *testing.T) {
	raw := []byte(`{"name":"Bad `)
	raw = append(raw, 0xff)
	raw = append(raw, []byte(` Name","category":"food","expires":"2027-01-01"}`)...)

	st := &ledger.Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	h := (&server{store: st}).routes()
	rec := doReq(t, h, "POST", "/api/items", "127.0.0.1:8771", "", string(raw))
	if rec.Code != 400 {
		t.Fatalf("POST status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "UTF-8") {
		t.Fatalf("POST error = %q, want a UTF-8 reason", rec.Body.String())
	}
	items, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("POST saved invalid UTF-8 item: %+v", items)
	}

	existing := ledger.Item{ID: "existing", Name: "Good Name", Category: ledger.CategoryFood, Expires: "2027-01-01"}
	if err := st.Save([]ledger.Item{existing}); err != nil {
		t.Fatal(err)
	}
	rec = doReq(t, h, "PUT", "/api/items/existing", "127.0.0.1:8771", "", string(raw))
	if rec.Code != 400 {
		t.Fatalf("PUT status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "UTF-8") {
		t.Fatalf("PUT error = %q, want a UTF-8 reason", rec.Body.String())
	}
	got, ok, err := st.Get("existing")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.Name != existing.Name {
		t.Fatalf("PUT changed the existing item: got %+v, ok=%v", got, ok)
	}
}

func TestWriteEndpointsRejectUnpairedUTF16SurrogateEscape(t *testing.T) {
	raw := `{"name":"Bad \ud800 Name","category":"food","expires":"2027-01-01"}`

	st := &ledger.Store{Path: filepath.Join(t.TempDir(), "hoshobako.json")}
	h := (&server{store: st}).routes()
	rec := doReq(t, h, "POST", "/api/items", "127.0.0.1:8771", "", raw)
	if rec.Code != 400 {
		t.Fatalf("POST status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "surrogate") {
		t.Fatalf("POST error = %q, want a surrogate reason", rec.Body.String())
	}
	items, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("POST saved an unpaired-surrogate item: %+v", items)
	}

	existing := ledger.Item{ID: "existing", Name: "Good Name", Category: ledger.CategoryFood, Expires: "2027-01-01"}
	if err := st.Save([]ledger.Item{existing}); err != nil {
		t.Fatal(err)
	}
	rec = doReq(t, h, "PUT", "/api/items/existing", "127.0.0.1:8771", "", raw)
	if rec.Code != 400 {
		t.Fatalf("PUT status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "surrogate") {
		t.Fatalf("PUT error = %q, want a surrogate reason", rec.Body.String())
	}
	got, ok, err := st.Get("existing")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.Name != existing.Name {
		t.Fatalf("PUT changed the existing item: got %+v, ok=%v", got, ok)
	}
}

func TestWebImportBackupFailureLeavesLedgerUnchanged(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}
	oldItems := []ledger.Item{
		{ID: "old1", Name: "Old blender", Category: ledger.CategoryWarranty, Purchased: "2025-01-10", Months: 24},
	}
	if err := st.Save(oldItems); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(st.Path)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	for i := 0; i < 10; i++ {
		name := "backup-before-import-" + now.Add(time.Duration(i)*time.Second).Format("20060102-150405") + ".json"
		if err := os.Mkdir(filepath.Join(dataDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	newItems := []ledger.Item{
		{ID: "new1", Name: "New passport", Category: ledger.CategoryDocument, Expires: "2030-01-01"},
	}
	h := (&server{store: st}).routes()
	rec := doReq(t, h, "POST", "/api/import", "127.0.0.1:8771", "", importBody(t, newItems))
	if rec.Code != 500 {
		t.Fatalf("got %d, want 500", rec.Code)
	}
	after, err := os.ReadFile(st.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatalf("ledger changed after aborted import:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// Two imports within the same second must not collide on the backup
// file name: the earlier backup is the only copy of the ledger as it
// was before the first import, so the second backup has to take a
// different name instead of silently replacing it.
func TestBackupBeforeImportSameSecondKeepsBothBackups(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}

	ledgerA := []ledger.Item{
		{ID: "a1", Name: "Ledger A item", Category: ledger.CategoryWarranty, Purchased: "2025-01-10", Months: 24},
	}
	ledgerB := []ledger.Item{
		{ID: "b1", Name: "Ledger B item", Category: ledger.CategoryDocument, Expires: "2030-01-01"},
	}
	exportA, err := ledger.ExportJSON(ledgerA)
	if err != nil {
		t.Fatal(err)
	}
	exportB, err := ledger.ExportJSON(ledgerB)
	if err != nil {
		t.Fatal(err)
	}

	if err := st.Save(ledgerA); err != nil {
		t.Fatal(err)
	}
	name1, count1, err := backupBeforeImport(st)
	if err != nil {
		t.Fatal(err)
	}
	if count1 != len(ledgerA) {
		t.Fatalf("first backup count = %d, want %d", count1, len(ledgerA))
	}
	if err := st.Save(ledgerB); err != nil {
		t.Fatal(err)
	}
	name2, count2, err := backupBeforeImport(st)
	if err != nil {
		t.Fatal(err)
	}
	if count2 != len(ledgerB) {
		t.Fatalf("second backup count = %d, want %d", count2, len(ledgerB))
	}
	if name1 == name2 {
		t.Fatalf("both backups picked the same name %q", name1)
	}
	raw1, err := os.ReadFile(filepath.Join(dataDir, name1))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw1, exportA) {
		t.Fatalf("first backup no longer holds ledger A:\ngot:\n%s\nwant:\n%s", raw1, exportA)
	}
	raw2, err := os.ReadFile(filepath.Join(dataDir, name2))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw2, exportB) {
		t.Fatalf("second backup does not hold ledger B:\ngot:\n%s\nwant:\n%s", raw2, exportB)
	}
}

func TestGuardAllowsLocalhostGet(t *testing.T) {
	rec := doReq(t, testHandler(t), "GET", "/api/items", "127.0.0.1:8771", "", "")
	if rec.Code != 200 {
		t.Fatalf("got %d, want 200", rec.Code)
	}
}

func TestGuardRejectsForeignHost(t *testing.T) {
	rec := doReq(t, testHandler(t), "GET", "/api/items", "evil.example.com", "", "")
	if rec.Code != 403 {
		t.Fatalf("got %d, want 403", rec.Code)
	}
}

func TestGuardRejectsForeignOrigin(t *testing.T) {
	rec := doReq(t, testHandler(t), "POST", "/api/items", "127.0.0.1:8771", "http://evil.example.com", "{}")
	if rec.Code != 403 {
		t.Fatalf("got %d, want 403", rec.Code)
	}
}

func TestGuardRejectsMalformedOrigin(t *testing.T) {
	rec := doReq(t, testHandler(t), "POST", "/api/items", "127.0.0.1:8771", "http://[::1", "{}")
	if rec.Code != 403 {
		t.Fatalf("got %d, want 403", rec.Code)
	}
}

func TestGuardAllowsMatchingOrigin(t *testing.T) {
	rec := doReq(t, testHandler(t), "POST", "/api/items", "127.0.0.1:8771", "http://127.0.0.1:8771", "{}")
	if rec.Code == 403 {
		t.Fatalf("got 403 for matching origin, want non-403 (got %d)", rec.Code)
	}
}

func TestGuardAllowsMissingOrigin(t *testing.T) {
	rec := doReq(t, testHandler(t), "POST", "/api/items", "127.0.0.1:8771", "", "{}")
	if rec.Code == 403 {
		t.Fatalf("got 403 for missing origin, want non-403 (got %d)", rec.Code)
	}
}

func TestWebICSExportRecordsTimestampAndCalendarStatus(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}
	if _, err := st.Add(ledger.Item{Name: "Milk", Category: ledger.CategoryFood, Expires: "2027-01-01"}); err != nil {
		t.Fatal(err)
	}
	h := (&server{store: st}).routes()

	rec := doReq(t, h, "GET", "/api/export.ics", "127.0.0.1:8771", "", "")
	if rec.Code != 200 {
		t.Fatalf("export status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "BEGIN:VCALENDAR") {
		t.Fatalf("export response is not ICS: %q", rec.Body.String())
	}
	last, err := st.LastICSExportAt()
	if err != nil {
		t.Fatal(err)
	}
	if last == "" {
		t.Fatal("web ICS export did not record its timestamp")
	}

	rec = doReq(t, h, "GET", "/api/calendar-status", "127.0.0.1:8771", "", "")
	if rec.Code != 200 {
		t.Fatalf("calendar status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Unreflected     int    `json:"unreflected"`
		LastICSExportAt string `json:"last_ics_export_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.LastICSExportAt == "" {
		t.Fatal("calendar status omitted the export timestamp")
	}
	if status.Unreflected != 0 {
		t.Fatalf("unreflected immediately after export = %d, want 0", status.Unreflected)
	}

	time.Sleep(2 * time.Millisecond)
	if _, err := st.Add(ledger.Item{Name: "Bread", Category: ledger.CategoryFood, Expires: "2027-01-02"}); err != nil {
		t.Fatal(err)
	}
	rec = doReq(t, h, "GET", "/api/calendar-status", "127.0.0.1:8771", "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Unreflected != 1 {
		t.Fatalf("unreflected after adding one item = %d, want 1", status.Unreflected)
	}
}

func TestCLIListShowsICSStaleness(t *testing.T) {
	dataDir := t.TempDir()
	st := &ledger.Store{Path: filepath.Join(dataDir, "hoshobako.json")}
	if err := os.MkdirAll(st.PhotosDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Add(ledger.Item{Name: "Milk", Category: ledger.CategoryFood, Expires: "2027-01-01"}); err != nil {
		t.Fatal(err)
	}

	exe := buildHoshobako(t)
	run := func(args ...string) (string, string, error) {
		cmd := exec.Command(exe, args...)
		cmd.Env = append(os.Environ(), "HOSHOBAKO_DATA_DIR="+dataDir)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	stdout, stderr, err := run("list")
	if err != nil {
		t.Fatalf("list before export: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "calendar: no .ics export recorded; 1 item(s) unreflected") {
		t.Fatalf("list before export missing unexported line:\n%s", stdout)
	}

	icsPath := filepath.Join(t.TempDir(), "reminders.ics")
	if _, stderr, err := run("export", "ics", icsPath); err != nil {
		t.Fatalf("export ics: %v\n%s", err, stderr)
	}
	stdout, stderr, err = run("list")
	if err != nil {
		t.Fatalf("list after export: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "calendar: 0 item(s) added or changed since the last .ics export") {
		t.Fatalf("list after export missing up-to-date line:\n%s", stdout)
	}

	if _, stderr, err := run("add", "-name", "Bread", "-category", "food", "-expires", "2027-01-02"); err != nil {
		t.Fatalf("add: %v\n%s", err, stderr)
	}
	stdout, stderr, err = run("due")
	if err != nil {
		t.Fatalf("due after add: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "calendar: 1 item(s) added or changed since the last .ics export") {
		t.Fatalf("due after add missing stale count:\n%s", stdout)
	}
}
