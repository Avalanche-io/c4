package c4m

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

func TestNewManifest(t *testing.T) {
	m := NewManifest()
	if m == nil {
		t.Fatal("NewManifest() returned nil")
	}
	if m.Version != "1.0" {
		t.Errorf("Version = %q, want %q", m.Version, "1.0")
	}
	if len(m.Entries) != 0 {
		t.Errorf("Entries length = %d, want 0", len(m.Entries))
	}
}

func TestManifestAddEntry(t *testing.T) {
	m := NewManifest()
	e1 := &Entry{Name: "file1.txt"}
	e2 := &Entry{Name: "file2.txt"}
	
	m.AddEntry(e1)
	if len(m.Entries) != 1 {
		t.Errorf("After first add: length = %d, want 1", len(m.Entries))
	}
	
	m.AddEntry(e2)
	if len(m.Entries) != 2 {
		t.Errorf("After second add: length = %d, want 2", len(m.Entries))
	}
	
	if m.Entries[0] != e1 || m.Entries[1] != e2 {
		t.Error("Entries not added in correct order")
	}
}

func TestManifestSortDeduplicates(t *testing.T) {
	m := NewManifest()

	// Simulate running "c4 cp . project.c4m:" twice — entries are appended
	m.AddEntry(&Entry{Name: "data.txt", Size: 10})
	m.AddEntry(&Entry{Name: "hello.txt", Size: 20})
	m.AddEntry(&Entry{Name: "data.txt", Size: 18})  // duplicate, newer
	m.AddEntry(&Entry{Name: "hello.txt", Size: 17}) // duplicate, newer

	m.SortEntries()

	if len(m.Entries) != 2 {
		t.Fatalf("expected 2 entries after dedup, got %d", len(m.Entries))
	}
	// Last occurrence should win (most recently added)
	for _, e := range m.Entries {
		switch e.Name {
		case "data.txt":
			if e.Size != 18 {
				t.Errorf("data.txt size: got %d, want 18", e.Size)
			}
		case "hello.txt":
			if e.Size != 17 {
				t.Errorf("hello.txt size: got %d, want 17", e.Size)
			}
		default:
			t.Errorf("unexpected entry: %s", e.Name)
		}
	}
}

func TestManifestSortDeduplicatesNested(t *testing.T) {
	m := NewManifest()

	// Same-name files in different directories are NOT duplicates
	m.AddEntry(&Entry{Name: "dir1/", Mode: os.ModeDir, Size: -1, Depth: 0})
	m.AddEntry(&Entry{Name: "data.txt", Size: 10, Depth: 1})
	m.AddEntry(&Entry{Name: "dir2/", Mode: os.ModeDir, Size: -1, Depth: 0})
	m.AddEntry(&Entry{Name: "data.txt", Size: 20, Depth: 1})

	m.SortEntries()

	// Should have 4 entries: dir1/, data.txt(d1), dir2/, data.txt(d1)
	if len(m.Entries) != 4 {
		t.Fatalf("expected 4 entries, got %d", len(m.Entries))
	}
}

func TestManifestSort(t *testing.T) {
	m := NewManifest()
	
	// Add entries in wrong order
	m.AddEntry(&Entry{Name: "file10.txt"})
	m.AddEntry(&Entry{Name: "file2.txt"})
	m.AddEntry(&Entry{Name: "file1.txt"})
	m.AddEntry(&Entry{Name: "dir1/", Mode: os.ModeDir})
	
	m.SortEntries()

	// Check natural sort order - files before directories at same depth
	expected := []string{"file1.txt", "file2.txt", "file10.txt", "dir1/"}
	for i, e := range m.Entries {
		if e.Name != expected[i] {
			t.Errorf("Entry[%d] = %q, want %q", i, e.Name, expected[i])
		}
	}
}

func TestManifestEncode(t *testing.T) {
	testTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	testID, _ := c4.Parse("c41j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB")

	tests := []struct {
		name     string
		manifest *Manifest
		want     string
	}{
		{
			name: "basic manifest",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{
						Mode:      0644,
						Timestamp: testTime,
						Size:      100,
						Name:      "file1.txt",
						C4ID:      testID,
						Depth:     0,
					},
				},
			},
			want: "-rw-r--r-- 2024-01-15T10:30:00Z 100 file1.txt c41j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := NewEncoder(&buf).Encode(tt.manifest)
			if err != nil {
				t.Fatalf("Encode() error = %v", err)
			}
			if got := buf.String(); got != tt.want {
				t.Errorf("Encode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestManifestCanonical(t *testing.T) {
	testTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	fileID, _ := c4.Parse("c41j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB")
	dirID, _ := c4.Parse("c42j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB")
	
	tests := []struct {
		name     string
		manifest *Manifest
		want     string
	}{
		{
			name: "single level manifest",
			manifest: &Manifest{
				Entries: []*Entry{
					{
						Mode:      0644,
						Timestamp: testTime,
						Size:      100,
						Name:      "file1.txt",
						C4ID:      fileID,
						Depth:     0,
					},
					{
						Mode:      os.ModeDir | 0755,
						Timestamp: testTime,
						Size:      4096,
						Name:      "dir1/",
						C4ID:      dirID,
						Depth:     0,
					},
				},
			},
			// Files before directories in canonical form
			want: "-rw-r--r-- 2024-01-15T10:30:00Z 100 file1.txt c41j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB\n" +
				"drwxr-xr-x 2024-01-15T10:30:00Z 4096 dir1/ c42j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB\n",
		},
		{
			name: "multi-level manifest (only depth 0 included)",
			manifest: &Manifest{
				Entries: []*Entry{
					{
						Mode:      0644,
						Timestamp: testTime,
						Size:      100,
						Name:      "file1.txt",
						C4ID:      fileID,
						Depth:     0,
					},
					{
						Mode:      os.ModeDir | 0755,
						Timestamp: testTime,
						Size:      4096,
						Name:      "dir1/",
						C4ID:      dirID,
						Depth:     0,
					},
					{
						Mode:      0644,
						Timestamp: testTime,
						Size:      200,
						Name:      "file2.txt",
						C4ID:      fileID,
						Depth:     1, // Should be excluded
					},
				},
			},
			// Only depth 0 entries
			want: "-rw-r--r-- 2024-01-15T10:30:00Z 100 file1.txt c41j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB\n" +
				"drwxr-xr-x 2024-01-15T10:30:00Z 4096 dir1/ c42j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB\n",
		},
		{
			name: "empty manifest",
			manifest: &Manifest{
				Entries: []*Entry{},
			},
			want: "",
		},
	}
	
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.manifest.Canonical()
			if got != tt.want {
				t.Errorf("Canonical() = %q, want %q", got, tt.want)
			}
			// WriteCanonical must produce byte-identical output to Canonical.
			var buf bytes.Buffer
			if err := tt.manifest.WriteCanonical(&buf); err != nil {
				t.Fatalf("WriteCanonical() error = %v", err)
			}
			if buf.String() != tt.want {
				t.Errorf("WriteCanonical() = %q, want %q", buf.String(), tt.want)
			}
		})
	}
}

func TestManifestComputeC4ID(t *testing.T) {
	testTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	fileID, _ := c4.Parse("c41j3C6Jqga95PL2zmZVBWixAUhoWDNmwamiWiNTDAMRL1UWqe4WdtYjSozRijRSokEsaTnYyxoCBt43u4sfqWG2uB")
	
	m := &Manifest{
		Entries: []*Entry{
			{
				Mode:      0644,
				Timestamp: testTime,
				Size:      100,
				Name:      "file1.txt",
				C4ID:      fileID,
				Depth:     0,
			},
		},
	}
	
	id := m.ComputeC4ID()
	if id.IsNil() {
		t.Error("ComputeC4ID() returned nil ID")
	}
	
	// Compute again to ensure consistency
	id2 := m.ComputeC4ID()
	if id.String() != id2.String() {
		t.Errorf("ComputeC4ID() not consistent: %v != %v", id, id2)
	}
	
	// The ID should be the C4 of the canonical form
	canonical := m.Canonical()
	expectedID := c4.Identify(strings.NewReader(canonical))
	if id.String() != expectedID.String() {
		t.Errorf("ComputeC4ID() = %v, want %v (from canonical)", id, expectedID)
	}
}

func TestManifestGetEntry(t *testing.T) {
	m := NewManifest()
	e1 := &Entry{Name: "file1.txt", Depth: 0}
	eDir := &Entry{Name: "dir1/", Depth: 0, Mode: os.ModeDir}
	e2 := &Entry{Name: "file2.txt", Depth: 1}
	m.AddEntry(e1)
	m.AddEntry(eDir)
	m.AddEntry(e2)

	tests := []struct {
		path string
		want *Entry
	}{
		{"file1.txt", e1},
		{"dir1/file2.txt", e2},  // full path for nested entry
		{"file2.txt", nil},      // bare name doesn't work for nested entries
		{"nonexistent.txt", nil},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got := m.GetEntry(tt.path)
			if got != tt.want {
				t.Errorf("GetEntry(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}

	// GetEntryByName still works with bare names
	if got := m.GetEntryByName("file2.txt"); got != e2 {
		t.Errorf("GetEntryByName(\"file2.txt\") = %v, want %v", got, e2)
	}
}

func TestManifestGetEntriesAtDepth(t *testing.T) {
	m := NewManifest()
	e0a := &Entry{Name: "file1.txt", Depth: 0}
	e0b := &Entry{Name: "file2.txt", Depth: 0}
	eDir := &Entry{Name: "dir/", Depth: 0, Mode: os.ModeDir}
	e1a := &Entry{Name: "file3.txt", Depth: 1}
	e1b := &Entry{Name: "file4.txt", Depth: 1}
	eSub := &Entry{Name: "sub/", Depth: 1, Mode: os.ModeDir}
	e2 := &Entry{Name: "file5.txt", Depth: 2}

	m.AddEntry(e0a)
	m.AddEntry(e0b)
	m.AddEntry(eDir)
	m.AddEntry(e1a)
	m.AddEntry(e1b)
	m.AddEntry(eSub)
	m.AddEntry(e2)
	
	tests := []struct {
		depth int
		want  int
	}{
		{0, 3}, // file1.txt, file2.txt, dir/
		{1, 3}, // file3.txt, file4.txt, sub/
		{2, 1}, // file5.txt
		{3, 0},
	}
	
	for _, tt := range tests {
		t.Run(string(rune(tt.depth)), func(t *testing.T) {
			entries := m.GetEntriesAtDepth(tt.depth)
			if len(entries) != tt.want {
				t.Errorf("GetEntriesAtDepth(%d) returned %d entries, want %d", tt.depth, len(entries), tt.want)
			}
		})
	}
}

func TestManifestValidate(t *testing.T) {
	testTime := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	
	tests := []struct {
		name    string
		manifest *Manifest
		wantErr bool
		errMsg  string
	}{
		{
			name: "valid manifest",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{
						Name:      "file1.txt",
						Timestamp: testTime,
						Size:      100,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "missing version",
			manifest: &Manifest{
				Entries: []*Entry{},
			},
			wantErr: true,
			errMsg:  "missing version",
		},
		{
			name: "duplicate paths",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{Name: "file1.txt", Timestamp: testTime, Size: 100},
					{Name: "file1.txt", Timestamp: testTime, Size: 200},
				},
			},
			wantErr: true,
			errMsg:  "duplicate path",
		},
		{
			name: "empty name",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{Name: "", Timestamp: testTime, Size: 100},
				},
			},
			wantErr: true,
			errMsg:  "empty name",
		},
		{
			name: "null timestamp is valid",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{Name: "file.txt", Size: 100},
				},
			},
			wantErr: false,
		},
		{
			name: "null size is valid",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{Name: "file.txt", Timestamp: testTime, Size: -1},
				},
			},
			wantErr: false,
		},
		{
			name: "path traversal ../",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{Name: "../file.txt", Timestamp: testTime, Size: 100},
				},
			},
			wantErr: true,
			errMsg:  "path traversal",
		},
		{
			name: "path traversal ./",
			manifest: &Manifest{
				Version: "1.0",
				Entries: []*Entry{
					{Name: "./file.txt", Timestamp: testTime, Size: 100},
				},
			},
			wantErr: true,
			errMsg:  "path traversal",
		},
	}
	
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.manifest.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
				t.Errorf("Validate() error = %q, want containing %q", err.Error(), tt.errMsg)
			}
		})
	}
}

func TestManifestHasNullValues(t *testing.T) {
	testTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		entries []*Entry
		want    bool
	}{
		{
			name:    "empty manifest",
			entries: nil,
			want:    false,
		},
		{
			name: "all valid entries",
			entries: []*Entry{
				{Mode: 0644, Timestamp: testTime, Size: 100, Name: "a.txt"},
				{Mode: 0644, Timestamp: testTime, Size: 200, Name: "b.txt"},
			},
			want: false,
		},
		{
			name: "one entry with null size",
			entries: []*Entry{
				{Mode: 0644, Timestamp: testTime, Size: 100, Name: "a.txt"},
				{Mode: 0644, Timestamp: testTime, Size: -1, Name: "b.txt"},
			},
			want: true,
		},
		{
			name: "one entry with null timestamp",
			entries: []*Entry{
				{Mode: 0644, Timestamp: time.Unix(0, 0), Size: 100, Name: "a.txt"},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &Manifest{Version: "1.0", Entries: tt.entries}
			if got := m.HasNullValues(); got != tt.want {
				t.Errorf("HasNullValues() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCanonicalize(t *testing.T) {
	t.Run("null mode stays null after canonicalize", func(t *testing.T) {
		m := NewManifest()
		m.AddEntry(&Entry{
			Name:      "file.txt",
			Size:      100,
			Timestamp: time.Now().UTC(),
			Mode:      0, // Null mode
			C4ID:      c4.Identify(strings.NewReader("test")),
		})

		m.Canonicalize()

		if m.Entries[0].Mode != 0 {
			t.Errorf("expected null mode to stay 0, got %o", m.Entries[0].Mode)
		}
	})

	t.Run("null dir mode stays null after canonicalize", func(t *testing.T) {
		m := NewManifest()
		m.AddEntry(&Entry{
			Name:      "dir/",
			Size:      0,
			Timestamp: time.Now().UTC(),
			Mode:      0, // Null mode
			C4ID:      c4.ID{},
		})

		m.Canonicalize()

		if m.Entries[0].Mode != 0 {
			t.Errorf("expected null mode to stay 0, got %o", m.Entries[0].Mode)
		}
	})

	t.Run("null timestamps stay null after canonicalize", func(t *testing.T) {
		m := NewManifest()
		m.AddEntry(&Entry{
			Name:      "file.txt",
			Size:      100,
			Timestamp: NullTimestamp(),
			Mode:      0644,
			C4ID:      c4.Identify(strings.NewReader("test")),
		})

		m.Canonicalize()

		if !m.Entries[0].Timestamp.Equal(NullTimestamp()) {
			t.Errorf("expected null timestamp to stay null, got %v", m.Entries[0].Timestamp)
		}
	})

	t.Run("null size stays null after canonicalize", func(t *testing.T) {
		m := NewManifest()
		m.AddEntry(&Entry{
			Name:      "file.txt",
			Size:      -1, // Null size
			Timestamp: time.Now().UTC(),
			Mode:      0644,
			C4ID:      c4.Identify(strings.NewReader("test")),
		})

		m.Canonicalize()

		if m.Entries[0].Size != -1 {
			t.Errorf("expected null size to stay -1, got %d", m.Entries[0].Size)
		}
	})

	t.Run("propagates metadata from children to parents", func(t *testing.T) {
		now := time.Now().UTC()
		m := NewManifest()

		// Add directory with null values
		m.AddEntry(&Entry{
			Name:      "dir/",
			Size:      -1,
			Timestamp: time.Unix(0, 0),
			Mode:      os.ModeDir,
			Depth:     0,
		})

		// Add child file with real values
		m.AddEntry(&Entry{
			Name:      "file.txt",
			Size:      100,
			Timestamp: now,
			Mode:      0644,
			C4ID:      c4.Identify(strings.NewReader("test")),
			Depth:     1,
		})

		m.Canonicalize()

		// Directory size = child content (100) + c4m content size of the one-level listing
		// The child's canonical line is ~135 chars + newline = 136 bytes
		dirSize := m.Entries[0].Size
		if dirSize <= 100 {
			t.Errorf("expected dir size > 100 (children + c4m overhead), got %d", dirSize)
		}
		// Verify it equals 100 + the c4m content size
		child := m.Entries[1]
		expectedC4mSize := int64(len(child.Canonical())) + 1
		if dirSize != 100+expectedC4mSize {
			t.Errorf("expected dir size %d (100 + %d c4m), got %d", 100+expectedC4mSize, expectedC4mSize, dirSize)
		}
	})
}
// ----------------------------------------------------------------------------
// Propagate Tests (merged from propagate_test.go)
// ----------------------------------------------------------------------------

// expectedDirSize computes the expected directory size: sum of children's sizes
// plus the byte length of the canonical c4m listing of those children.
// Returns -1 if any child has null size.
func expectedDirSize(entries []*Entry) int64 {
	var total int64
	for _, e := range entries {
		if e.Size < 0 {
			return -1
		}
		total += e.Size
	}
	for _, e := range entries {
		total += int64(len(e.Canonical())) + 1
	}
	return total
}

func TestPropagateMetadata(t *testing.T) {
	t1 := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2024, 3, 10, 12, 0, 0, 0, time.UTC)

	t.Run("propagates size to directory", func(t *testing.T) {
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: -1, Timestamp: t1, Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t1, Depth: 1}
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: t1, Depth: 1}

		children := []*Entry{file1, file2}
		want := expectedDirSize(children)

		entries := []*Entry{dir, file1, file2}
		PropagateMetadata(entries)

		if dir.Size != want {
			t.Errorf("dir size: got %d, want %d", dir.Size, want)
		}
	})

	// A directory's timestamp is its own; a null one is never filled from
	// its contents (ruled by the maintainer, 2026-11-24). Through 1.0.26
	// these two cases gave the directory t2, its newest child's time.
	t.Run("null directory timestamp stays null over timed children", func(t *testing.T) {
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: 0, Timestamp: time.Unix(0, 0), Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t1, Depth: 1}
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: t2, Depth: 1}
		file3 := &Entry{Name: "c.txt", Size: 300, Timestamp: t3, Depth: 1}

		entries := []*Entry{dir, file1, file2, file3}
		PropagateMetadata(entries)

		if !dir.TimestampIsNull() {
			t.Errorf("dir timestamp: got %v, want null", dir.Timestamp)
		}
	})

	t.Run("derives size and leaves a null timestamp null", func(t *testing.T) {
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t1, Depth: 1}
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: t2, Depth: 1}

		children := []*Entry{file1, file2}
		want := expectedDirSize(children)

		entries := []*Entry{dir, file1, file2}
		PropagateMetadata(entries)

		if dir.Size != want {
			t.Errorf("dir size: got %d, want %d", dir.Size, want)
		}
		if !dir.TimestampIsNull() {
			t.Errorf("dir timestamp: got %v, want null", dir.Timestamp)
		}
	})

	t.Run("does not overwrite explicit values", func(t *testing.T) {
		explicitTime := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: 999, Timestamp: explicitTime, Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t2, Depth: 1}

		entries := []*Entry{dir, file1}
		PropagateMetadata(entries)

		// Values should remain unchanged
		if dir.Size != 999 {
			t.Errorf("dir size should not change: got %d, want 999", dir.Size)
		}
		if !dir.Timestamp.Equal(explicitTime) {
			t.Errorf("dir timestamp should not change: got %v, want %v", dir.Timestamp, explicitTime)
		}
	})

	t.Run("handles nested directories", func(t *testing.T) {
		root := &Entry{Name: "root/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 0}
		subdir := &Entry{Name: "sub/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 1}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t1, Depth: 2}
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: t2, Depth: 1}

		// subdir's expected size: file1 content + c4m listing of file1
		wantSubdir := expectedDirSize([]*Entry{file1})

		entries := []*Entry{root, subdir, file1, file2}
		PropagateMetadata(entries)

		// subdir should get file1's content + c4m overhead
		if subdir.Size != wantSubdir {
			t.Errorf("subdir size: got %d, want %d", subdir.Size, wantSubdir)
		}
		if !subdir.TimestampIsNull() {
			t.Errorf("subdir timestamp: got %v, want null", subdir.Timestamp)
		}

		// root's expected size: after subdir is resolved, root's children are
		// subdir (with updated size) and file2. We must use the actual subdir
		// entry (which now has its computed size) to get the right c4m content size.
		wantRoot := expectedDirSize([]*Entry{subdir, file2})
		if root.Size != wantRoot {
			t.Errorf("root size: got %d, want %d", root.Size, wantRoot)
		}
		// root's timestamp is its own, null here, and stays null
		if !root.TimestampIsNull() {
			t.Errorf("root timestamp: got %v, want null", root.Timestamp)
		}
	})

	t.Run("skips non-directory entries", func(t *testing.T) {
		file := &Entry{Name: "file.txt", Size: -1, Timestamp: time.Unix(0, 0), Depth: 0}
		entries := []*Entry{file}
		PropagateMetadata(entries)

		// File should not be modified (null values preserved)
		if file.Size != -1 {
			t.Errorf("file size should remain null: got %d", file.Size)
		}
	})

	t.Run("handles empty entries", func(t *testing.T) {
		entries := []*Entry{}
		PropagateMetadata(entries) // Should not panic
	})

	t.Run("nil-infectious size: one child null makes parent null", func(t *testing.T) {
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: -1, Timestamp: t1, Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t1, Depth: 1}
		file2 := &Entry{Name: "b.txt", Size: -1, Timestamp: t2, Depth: 1} // null size

		entries := []*Entry{dir, file1, file2}
		PropagateMetadata(entries)

		if dir.Size != -1 {
			t.Errorf("dir size should be null (-1) when child has null size, got %d", dir.Size)
		}
	})

	t.Run("null child timestamp: parent's null timestamp stays null", func(t *testing.T) {
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: 100, Timestamp: t1, Depth: 1}
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: time.Unix(0, 0), Depth: 1} // null timestamp

		children := []*Entry{file1, file2}
		want := expectedDirSize(children)

		entries := []*Entry{dir, file1, file2}
		PropagateMetadata(entries)

		if !dir.Timestamp.Equal(NullTimestamp()) {
			t.Errorf("dir timestamp should be null when child has null timestamp, got %v", dir.Timestamp)
		}
		// Size should still be computed since all child sizes are known
		if dir.Size != want {
			t.Errorf("dir size should be %d (size is independent of timestamp), got %d", want, dir.Size)
		}
	})

	t.Run("nil-infectious deep nesting: grandchild null propagates to root", func(t *testing.T) {
		root := &Entry{Name: "root/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 0}
		subdir := &Entry{Name: "sub/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 1}
		file1 := &Entry{Name: "a.txt", Size: -1, Timestamp: t1, Depth: 2}  // null size in grandchild
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: t2, Depth: 1} // known size at depth 1

		entries := []*Entry{root, subdir, file1, file2}
		PropagateMetadata(entries)

		// subdir gets null size from its child
		if subdir.Size != -1 {
			t.Errorf("subdir size should be null (-1), got %d", subdir.Size)
		}
		// root gets null size because subdir (a direct child) has null size
		if root.Size != -1 {
			t.Errorf("root size should be null (-1) due to grandchild nil propagation, got %d", root.Size)
		}
	})

	t.Run("nil-infectious size; timestamp untouched", func(t *testing.T) {
		dir := &Entry{Name: "dir/", Mode: os.ModeDir, Size: -1, Timestamp: time.Unix(0, 0), Depth: 0}
		file1 := &Entry{Name: "a.txt", Size: -1, Timestamp: t1, Depth: 1}  // null size, known timestamp
		file2 := &Entry{Name: "b.txt", Size: 200, Timestamp: t2, Depth: 1} // known size, known timestamp

		entries := []*Entry{dir, file1, file2}
		PropagateMetadata(entries)

		// Size should be null (one child has null size)
		if dir.Size != -1 {
			t.Errorf("dir size should be null (-1), got %d", dir.Size)
		}
		// Timestamp is never derived from children, even when all are known
		if !dir.TimestampIsNull() {
			t.Errorf("dir timestamp should stay null, got %v", dir.Timestamp)
		}
	})
}

