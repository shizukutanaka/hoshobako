package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unicode/utf8"
)

// Store is the on-disk ledger: one JSON file plus a photos/ directory.
type Store struct {
	Path string // full path of the JSON data file
}

type fileFormat struct {
	Version         int    `json:"version"`
	Items           []Item `json:"items"`
	LastICSExportAt string `json:"last_ics_export_at,omitempty"`
}

// DataDir returns Hoshobako's data directory for this user, honouring
// HOSHOBAKO_DATA_DIR, then the platform convention
// (%APPDATA%\Hoshobako on Windows, ~/Library/Application Support/Hoshobako on
// macOS, $XDG_DATA_HOME/hoshobako or ~/.local/share/hoshobako elsewhere).
func DataDir() (string, error) {
	if d := os.Getenv("HOSHOBAKO_DATA_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Hoshobako"), nil
}

// OpenStore resolves the store location and ensures its directories exist.
func OpenStore() (*Store, error) {
	dir, err := DataDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "photos"), 0o755); err != nil {
		return nil, err
	}
	return &Store{Path: filepath.Join(dir, "hoshobako.json")}, nil
}

// Dir returns the directory holding the data file.
func (s *Store) Dir() string { return filepath.Dir(s.Path) }

// PhotosDir returns the directory that holds receipt photos.
func (s *Store) PhotosDir() string { return filepath.Join(s.Dir(), "photos") }

// utf8BOM is the UTF-8 byte-order mark. Text editors on Windows —
// the platform Hoshobako primarily targets — commonly prepend it
// when saving a file, and the data file is promised to stay readable
// plain JSON, so a hand-saved copy must not turn "corrupted" over
// three bytes that carry no information. trimBOM removes it before
// parsing; everything after it is validated exactly as before.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

func trimBOM(raw []byte) []byte { return bytes.TrimPrefix(raw, utf8BOM) }

var errUnpairedSurrogate = errors.New("JSON string contains an unpaired UTF-16 surrogate escape")

func ValidateJSONUnicodeEscapes(raw []byte) error {
	inString := false
	pendingHighSurrogate := false
	for i := 0; i < len(raw); i++ {
		if !inString {
			if raw[i] == '"' {
				inString = true
				pendingHighSurrogate = false
			}
			continue
		}
		switch raw[i] {
		case '"':
			if pendingHighSurrogate {
				return errUnpairedSurrogate
			}
			inString = false
		case '\\':
			if i+1 >= len(raw) {
				return nil
			}
			if raw[i+1] != 'u' {
				if pendingHighSurrogate {
					return errUnpairedSurrogate
				}
				i++
				continue
			}
			if i+6 > len(raw) {
				return nil
			}
			value64, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 32)
			if err != nil {
				return nil
			}
			value := int(value64)
			switch {
			case 0xD800 <= value && value <= 0xDBFF:
				if pendingHighSurrogate {
					return errUnpairedSurrogate
				}
				pendingHighSurrogate = true
			case 0xDC00 <= value && value <= 0xDFFF:
				if !pendingHighSurrogate {
					return errUnpairedSurrogate
				}
				pendingHighSurrogate = false
			default:
				if pendingHighSurrogate {
					return errUnpairedSurrogate
				}
			}
			i += 5
		}
	}
	return nil
}

func parseDataFile(raw []byte) (fileFormat, error) {
	if len(raw) > MaxDataBytes {
		return fileFormat{}, fmt.Errorf("data file is corrupted: file is %d bytes, over the %d-byte limit", len(raw), MaxDataBytes)
	}
	raw = trimBOM(raw)
	if len(raw) == 0 {
		return fileFormat{Version: 1, Items: []Item{}}, nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fileFormat{}, errors.New("data file is corrupted: file is null")
	}
	if !utf8.Valid(raw) {
		return fileFormat{}, errors.New("data file is corrupted: file is not valid UTF-8")
	}
	if err := ValidateJSONUnicodeEscapes(raw); err != nil {
		return fileFormat{}, fmt.Errorf("data file is corrupted: %w", err)
	}
	var f fileFormat
	if err := json.Unmarshal(raw, &f); err != nil {
		return fileFormat{}, fmt.Errorf("data file is corrupted: %w", err)
	}
	if f.Version != 1 {
		return fileFormat{}, fmt.Errorf("data file is corrupted: unsupported format version %d", f.Version)
	}
	if f.LastICSExportAt != "" {
		if _, err := time.Parse(time.RFC3339Nano, f.LastICSExportAt); err != nil {
			return fileFormat{}, fmt.Errorf("data file is corrupted: last_ics_export_at must be RFC3339: %q", f.LastICSExportAt)
		}
	}
	if f.Items == nil {
		f.Items = []Item{}
	}
	if len(f.Items) > MaxItems {
		return fileFormat{}, fmt.Errorf("data file is corrupted: %d items, over the %d-item limit", len(f.Items), MaxItems)
	}
	seen := make(map[string]bool, len(f.Items))
	for i := range f.Items {
		if err := f.Items[i].Validate(); err != nil {
			return fileFormat{}, fmt.Errorf("data file is corrupted: item %d (%q): %w", i, f.Items[i].Name, err)
		}
		if f.Items[i].ID == "" {
			return fileFormat{}, fmt.Errorf("data file is corrupted: item %d has an empty ID", i)
		}
		if seen[f.Items[i].ID] {
			return fileFormat{}, fmt.Errorf("data file is corrupted: duplicate item ID %q at item %d", f.Items[i].ID, i)
		}
		seen[f.Items[i].ID] = true
	}
	return f, nil
}

// Load reads all items. A missing file is an empty ledger, not an error.
func (s *Store) Load() ([]Item, error) {
	raw, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return []Item{}, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := parseDataFile(raw)
	if err != nil {
		return nil, err
	}
	return f.Items, nil
}

// LastICSExportAt returns when the ledger last recorded an ICS export.
// An empty string means no export has been recorded.
func (s *Store) LastICSExportAt() (string, error) {
	raw, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	f, err := parseDataFile(raw)
	if err != nil {
		return "", err
	}
	return f.LastICSExportAt, nil
}

// validateWritable applies the same per-item checks Load enforces, so a
// ledger written by Save can always be read back by Load. Save is the one
// choke point every write path (Add, Update, Delete, import) flows
// through, so the guard lives here rather than in each caller.
func validateWritable(items []Item) error {
	if len(items) > MaxItems {
		return fmt.Errorf("%d items, over the %d-item limit", len(items), MaxItems)
	}
	seen := make(map[string]bool, len(items))
	for i := range items {
		if err := items[i].Validate(); err != nil {
			return fmt.Errorf("item %d (%q): %w", i, items[i].Name, err)
		}
		if items[i].ID == "" {
			return fmt.Errorf("item %d has an empty ID", i)
		}
		if seen[items[i].ID] {
			return fmt.Errorf("duplicate item ID %q at item %d", items[i].ID, i)
		}
		seen[items[i].ID] = true
	}
	return nil
}

func (s *Store) preservedLastICSExportAt() string {
	raw, err := os.ReadFile(s.Path)
	if err != nil {
		return ""
	}
	f, err := parseDataFile(raw)
	if err != nil {
		return ""
	}
	return f.LastICSExportAt
}

func (s *Store) saveWithICSExportTime(items []Item, lastICSExportAt string) error {
	if err := validateWritable(items); err != nil {
		return fmt.Errorf("refusing to save an unreadable ledger: %w", err)
	}
	f := fileFormat{Version: 1, Items: items, LastICSExportAt: lastICSExportAt}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

// Save writes all items atomically (temp file + rename), so a crash or a
// power cut mid-write can never truncate the ledger. Items that Load
// would refuse are rejected before the file is touched. The ICS export
// timestamp already in the ledger is preserved across ordinary edits.
func (s *Store) Save(items []Item) error {
	return s.saveWithICSExportTime(items, s.preservedLastICSExportAt())
}

// Replace writes items as a different ledger. It deliberately drops the
// previous ledger's ICS export timestamp: after a restore there is no
// evidence that the restored items match the user's calendar, so they are
// conservatively counted as unreflected until the next export.
func (s *Store) Replace(items []Item) error {
	return s.saveWithICSExportTime(items, "")
}

// MarkICSExported records that the current ledger contents were written
// to an ICS export at now.
func (s *Store) MarkICSExported(now time.Time) error {
	items, err := s.Load()
	if err != nil {
		return err
	}
	return s.saveWithICSExportTime(items, now.UTC().Format(time.RFC3339Nano))
}

// Add validates and appends an item, assigning ID and timestamps.
func (s *Store) Add(it Item) (Item, error) {
	if err := it.Validate(); err != nil {
		return Item{}, err
	}
	items, err := s.Load()
	if err != nil {
		return Item{}, err
	}
	now := time.Now().Format(time.RFC3339Nano)
	// Load requires IDs to be unique, so never hand out one that is
	// already taken (ImportJSON checks generated IDs the same way).
	existing := make(map[string]bool, len(items))
	for _, other := range items {
		existing[other.ID] = true
	}
	for attempts := 0; ; attempts++ {
		it.ID = NewID()
		if !existing[it.ID] {
			break
		}
		if attempts >= 10 {
			return Item{}, errors.New("could not allocate a unique item ID")
		}
	}
	it.CreatedAt = now
	it.UpdatedAt = now
	items = append(items, it)
	if err := s.Save(items); err != nil {
		return Item{}, err
	}
	return it, nil
}

// Update replaces the item with the same ID.
func (s *Store) Update(it Item) (Item, error) {
	if err := it.Validate(); err != nil {
		return Item{}, err
	}
	items, err := s.Load()
	if err != nil {
		return Item{}, err
	}
	for i := range items {
		if items[i].ID == it.ID {
			previous := items[i]
			it.CreatedAt = previous.CreatedAt
			it.UpdatedAt = time.Now().Format(time.RFC3339Nano)
			it.CalendarChangedAt = previous.CalendarChangedAt
			if notificationRelevantChanged(previous, it) {
				it.CalendarChangedAt = it.UpdatedAt
			}
			items[i] = it
			return it, s.Save(items)
		}
	}
	return Item{}, fmt.Errorf("no such item: %s", it.ID)
}

// Delete removes the item with the given ID and its photo, if any.
func (s *Store) Delete(id string) error {
	items, err := s.Load()
	if err != nil {
		return err
	}
	out := items[:0]
	found := false
	var photo string
	for _, it := range items {
		if it.ID == id {
			found = true
			photo = it.Photo
			continue
		}
		out = append(out, it)
	}
	if !found {
		return fmt.Errorf("no such item: %s", id)
	}
	if err := s.Save(out); err != nil {
		return err
	}
	if photo != "" {
		_ = os.Remove(filepath.Join(s.PhotosDir(), filepath.Base(photo)))
	}
	return nil
}

// Get returns the item with the given ID.
func (s *Store) Get(id string) (Item, bool, error) {
	items, err := s.Load()
	if err != nil {
		return Item{}, false, err
	}
	for _, it := range items {
		if it.ID == id {
			return it, true, nil
		}
	}
	return Item{}, false, nil
}
