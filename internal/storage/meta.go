package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// MetaData is the subset of the DokuWiki meta array we expose. The full PHP
// array is a two-level map: "current" and "persistent", each holding keys
// such as date, user, title, sum and last_change.
type MetaData struct {
	Title       string
	Date        int64 // current.date.modified
	Created     int64 // current.date.created
	User        string
	Creator     string
	Summary     string // current.last_change.sum
	Revision    int64
	HasMetadata bool // a .meta file was present and decoded
}

// ReadMetaFile reads data/meta/<id>.meta and extracts the fields above.
func ReadMetaFile(path string) (MetaData, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return MetaData{}, nil
		}
		return MetaData{}, err
	}
	root, err := DecodePHPSerialize(data)
	if err != nil {
		return MetaData{}, err
	}
	return metaFromPHP(root), nil
}

func metaFromPHP(root PHPValue) MetaData {
	cur := root.Get("current")
	var m MetaData
	m.HasMetadata = true
	m.Title = cur.Get("title").AsString()
	m.User = cur.Get("user").AsString()
	m.Creator = cur.Get("creator").AsString()

	date := cur.Get("date")
	m.Date = date.Get("modified").AsInt()
	m.Created = date.Get("created").AsInt()

	last := cur.Get("last_change")
	m.Summary = last.Get("sum").AsString()
	if rev := last.Get("date").AsInt(); rev != 0 {
		m.Revision = rev
	} else {
		m.Revision = last.Get("timestamp").AsInt()
	}
	return m
}

// MetaFilePath returns the path of the .meta file for id.
func MetaFilePath(dataDir string, id PageID) (string, error) {
	return metaFilePathWithConfig(dataDir, id, IDConfig{})
}

func metaFilePathWithConfig(dataDir string, id PageID, cfg IDConfig) (string, error) {
	if dataDir == "" {
		return "", errEmptyDataDir
	}
	clean := CleanIDWithConfig(string(id), cfg)
	clean = strings.ReplaceAll(clean, ":", "/")
	rel, err := encodeFNSegment(clean, cfg.fnEncode())
	if err != nil {
		return "", err
	}
	base := dataDir
	if filepath.Base(filepath.Clean(base)) != "meta" {
		base = filepath.Join(base, "meta")
	}
	return filepath.Join(base, filepath.FromSlash(rel)) + ".meta", nil
}

// WriteMetaFile writes a minimal but valid DokuWiki .meta file for the
// supported fields. Unknown fields in the existing file are preserved when
// mergeExisting is true; this keeps byte compatibility for fields we do not
// manage (title, description, relations, etc.).
func WriteMetaFile(path string, m MetaData, mergeExisting bool) error {
	root := PHPValue{Type: 'a'}
	if mergeExisting {
		if data, err := os.ReadFile(path); err == nil {
			if decoded, err := DecodePHPSerialize(data); err == nil && decoded.Type == 'a' {
				root = decoded
			}
		}
	}
	if !root.Has("current") {
		root = phpArrayAdd(root, phpString("current"), PHPValue{Type: 'a'})
	}
	if !root.Has("persistent") {
		root = phpArrayAdd(root, phpString("persistent"), PHPValue{Type: 'a'})
	}

	cur := root.Get("current")
	cur = setMetaFields(cur, m)
	root = phpArraySet(root, phpString("current"), cur)

	// Keep "persistent" fields in sync with DokuWiki's p_set_metadata(),
	// which writes both the current and persistent arrays for plain keys.
	pers := root.Get("persistent")
	pers = setMetaFields(pers, m)
	root = phpArraySet(root, phpString("persistent"), pers)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWrite(path, EncodePHPSerialize(root), 0o644)
}

func setMetaFields(v PHPValue, m MetaData) PHPValue {
	if m.Title != "" {
		v = phpArraySet(v, phpString("title"), phpString(m.Title))
	}
	if m.User != "" {
		v = phpArraySet(v, phpString("user"), phpString(m.User))
	}
	if m.Creator != "" {
		v = phpArraySet(v, phpString("creator"), phpString(m.Creator))
	}
	if m.Date != 0 || m.Created != 0 {
		date := v.Get("date")
		if date.Type != 'a' {
			date = PHPValue{Type: 'a'}
		}
		if m.Created != 0 {
			date = phpArraySet(date, phpString("created"), phpInt(m.Created))
		}
		if m.Date != 0 {
			date = phpArraySet(date, phpString("modified"), phpInt(m.Date))
		}
		v = phpArraySet(v, phpString("date"), date)
	}
	if m.Summary != "" || m.Revision != 0 {
		last := v.Get("last_change")
		if last.Type != 'a' {
			last = PHPValue{Type: 'a'}
		}
		if m.Revision != 0 {
			last = phpArraySet(last, phpString("date"), phpInt(m.Revision))
			last = phpArraySet(last, phpString("timestamp"), phpInt(m.Revision))
		}
		if m.Summary != "" {
			last = phpArraySet(last, phpString("sum"), phpString(m.Summary))
		}
		v = phpArraySet(v, phpString("last_change"), last)
	}
	return v
}

func phpString(s string) PHPValue { return PHPValue{Type: 's', Str: s} }
func phpInt(n int64) PHPValue     { return PHPValue{Type: 'i', Int: n} }
func phpBool(b bool) PHPValue     { return PHPValue{Type: 'b', Bool: b} }

func phpArrayAdd(arr PHPValue, k, v PHPValue) PHPValue {
	arr.Keys = append(arr.Keys, k)
	arr.Vals = append(arr.Vals, v)
	return arr
}

func phpArraySet(arr PHPValue, k, v PHPValue) PHPValue {
	if arr.Type != 'a' {
		arr = PHPValue{Type: 'a'}
	}
	for i, key := range arr.Keys {
		if key.Type == k.Type && key.Str == k.Str && key.Int == k.Int {
			arr.Vals[i] = v
			return arr
		}
	}
	return phpArrayAdd(arr, k, v)
}

// ChangesEntry is one line in data/meta/<id>.changes.
type ChangesEntry struct {
	Date       int64
	IP         string
	Type       string
	ID         string
	User       string
	Summary    string
	Extra      string
	SizeChange int64
}

// ParseChangesLine parses a tab-separated DokuWiki changelog line.
func ParseChangesLine(line string) (ChangesEntry, error) {
	fields := strings.Split(strings.TrimRight(line, "\n\r"), "\t")
	if len(fields) < 7 {
		return ChangesEntry{}, fmt.Errorf("changelog: too few fields: %q", line)
	}
	date, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return ChangesEntry{}, fmt.Errorf("changelog: invalid date: %w", err)
	}
	e := ChangesEntry{
		Date: date, IP: fields[1], Type: fields[2], ID: fields[3],
		User: fields[4], Summary: fields[5], Extra: fields[6],
	}
	if len(fields) >= 8 {
		e.SizeChange, _ = strconv.ParseInt(fields[7], 10, 64)
	}
	return e, nil
}

// SortPageIDs returns ids sorted for deterministic ListPages output.
func SortPageIDs(ids []string) {
	sort.Strings(ids)
}
