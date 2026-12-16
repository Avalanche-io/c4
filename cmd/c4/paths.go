package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/store"
)

func runPaths(args []string) {
	fs := newFlags("paths")
	fs.parse(args)

	if len(fs.args) > 1 {
		fmt.Fprintf(os.Stderr, "Usage: c4 paths [<file.c4m> | -]\n")
		os.Exit(1)
	}

	var input *os.File
	if len(fs.args) == 0 {
		// No argument — read from stdin (if piped).
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) != 0 {
			fmt.Fprintf(os.Stderr, "Usage: c4 paths [<file.c4m> | -]\n")
			os.Exit(1)
		}
		input = os.Stdin
	} else if fs.args[0] == "-" {
		input = os.Stdin
	} else {
		f, err := os.Open(fs.args[0])
		if err != nil {
			fatalf("Error: %v", err)
		}
		defer f.Close()
		input = f
	}

	// Read all input lines to detect format. bufio.ScanLines removes the
	// line ending and nothing else: "\n", and one "\r" immediately before
	// it, so a CRLF list reads as its LF form (a last line with no "\n"
	// loses one "\r" that ends the input, the same ending without its "\n").
	// In a path list a line is then a name exactly. A c4m is decoded from
	// the bytes as read, so one with CR in it is refused as every reader
	// refuses it ("c4m requires LF"); through 1.0.27 its lines were read
	// leniently and its paths printed.
	raw, err := io.ReadAll(input)
	if err != nil {
		fatalf("Error reading input: %v", err)
	}
	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		fatalf("Error reading input: %v", err)
	}

	if isC4MPatchInput(lines) {
		c4mPatchToPaths(raw)
	} else if isC4MInput(lines) {
		c4mToPaths(raw)
	} else {
		pathsToC4M(lines)
	}
}

// isC4MInput returns true if the lines look like c4m format.
// A c4m entry line starts with either:
//   - A 10-character Unix mode string (e.g., "-rw-r--r--", "drwxr-xr-x")
//   - Whitespace followed by a mode string (indented child entry)
//   - A single "-" followed by space (null mode shorthand)
func isC4MInput(lines []string) bool {
	for _, line := range lines {
		if line == "" {
			continue
		}
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue
		}
		return looksLikeC4MLine(trimmed)
	}
	return false
}

// isC4MPatchInput returns true if the lines are a c4m patch stream, as
// written by c4 diff: a leading bare C4 ID (the base reference), then
// entry lines, optionally followed by further bare IDs (checkpoints, the
// closing validator). The first line that is not a bare ID must be an
// entry, so a plain list of ID-named files stays a path list.
//
// Detection trims, as the c4m decoder does (it skips a line of only
// whitespace and reads a bare ID with whitespace around it): the question
// here is whether the decoder would read the input as c4m. The trimmed text
// is used for nothing else; a path list's names come from the lines as read.
func isC4MPatchInput(lines []string) bool {
	sawID := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if isBareC4IDLine(trimmed) {
			sawID = true
			continue
		}
		return sawID && looksLikeC4MLine(trimmed)
	}
	return false
}

// isBareC4IDLine reports whether a trimmed line is exactly one C4 ID.
func isBareC4IDLine(line string) bool {
	if len(line) != 90 || !strings.HasPrefix(line, "c4") {
		return false
	}
	_, err := c4.Parse(line)
	return err == nil
}

// looksLikeC4MLine checks if a trimmed line starts with a valid c4m mode field.
func looksLikeC4MLine(line string) bool {
	if len(line) < 2 {
		return false
	}
	// Null mode shorthand: "- " at start
	if line[0] == '-' && line[1] == ' ' {
		return true
	}
	// Full 10-char mode string: type char + 9 permission chars
	if len(line) < 11 {
		return false
	}
	ch := line[0]
	if ch != '-' && ch != 'd' && ch != 'l' && ch != 'p' &&
		ch != 's' && ch != 'b' && ch != 'c' {
		return false
	}
	// Remaining 9 chars must be from the permission set.
	for i := 1; i < 10; i++ {
		c := line[i]
		if c != 'r' && c != 'w' && c != 'x' && c != '-' &&
			c != 's' && c != 'S' && c != 't' && c != 'T' {
			return false
		}
	}
	// Must be followed by a space (field separator).
	return line[10] == ' '
}

// c4mToPaths parses c4m input and prints one path per line.
func c4mToPaths(raw []byte) {
	m, err := c4m.NewDecoder(bytes.NewReader(raw)).Decode()
	if err != nil {
		fatalf("Error parsing c4m: %v", err)
	}

	printPaths(c4m.EntryPaths(m.Entries))
}

// c4mPatchToPaths prints the paths of the tree a fragment makes: a c4m
// that opens with a bare C4 ID is the section after that base, so its base
// is constructed from the configured store, as c4 patch and c4 log read it,
// and every path of the resolved tree is printed; with the base in no
// store, it is refused, naming the base, with nothing on stdout. Through
// 1.0.27 the section's names alone were printed, rc 0, as if they were the
// tree.
func c4mPatchToPaths(raw []byte) {
	var src store.Source
	if s := storeOrUnopened(); s != nil {
		src = s
	}
	m, err := c4m.DecodeResolved(bytes.NewReader(raw), src)
	if err != nil {
		fatalf("Error: %v", err)
	}
	printPaths(c4m.EntryPaths(m.Entries))
}

// printPaths prints the keys of paths in sorted order, one per line. A
// path no line can carry (one holding "\n", or ending in "\r", which a
// reader takes for the line ending) is refused before anything is written.
// Through 1.0.27 a name holding a newline was written as two lines.
func printPaths(paths map[string]*c4m.Entry) {
	// Sort paths for stable output.
	sorted := make([]string, 0, len(paths))
	for p := range paths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)

	var uncarriable []string
	for _, p := range sorted {
		if strings.Contains(p, "\n") || strings.HasSuffix(p, "\r") {
			uncarriable = append(uncarriable, p)
		}
	}
	if len(uncarriable) > 0 {
		refuseUncarriable(uncarriable)
	}

	for i, p := range sorted {
		if i > 0 {
			fmt.Println()
		}
		fmt.Print(p)
	}
	if len(sorted) > 0 {
		fmt.Println()
	}
}

// pathsToC4M takes path lines and builds a c4m with null metadata.
func pathsToC4M(lines []string) {
	// A path a c4m can't hold (absolute, or with an empty, "." or ".."
	// component) is refused before anything is written, naming each. Through
	// 1.0.26 such a line became a name the format forbids. Before this
	// check, the encoder refused the whole c4m and the error went unseen, so
	// the run wrote nothing, the good lines included, and exited 0.
	//
	// A line is a name exactly: only its line ending was removed when it was
	// read. A blank line is skipped; a line of spaces is a name. Through
	// 1.0.27 every line was trimmed, so " a.txt" and "a.txt " read as
	// "a.txt".
	var unholdable []string
	for _, line := range lines {
		if line != "" && !holdablePath(line) {
			unholdable = append(unholdable, line)
		}
	}
	if len(unholdable) > 0 {
		refuseUnholdable(unholdable)
	}

	// Collect unique paths and ensure parent directories exist.
	pathSet := make(map[string]bool)
	for _, line := range lines {
		if line == "" {
			continue
		}
		pathSet[line] = true
	}

	// Ensure parent directories exist for each path.
	allPaths := make(map[string]bool)
	for p := range pathSet {
		allPaths[p] = true
		// Add parent directories.
		parts := strings.Split(p, "/")
		for i := 1; i < len(parts); i++ {
			dir := strings.Join(parts[:i], "/") + "/"
			allPaths[dir] = true
		}
	}

	// Build sorted path list.
	sorted := make([]string, 0, len(allPaths))
	for p := range allPaths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)

	// Build manifest from paths.
	m := c4m.NewManifest()
	for _, p := range sorted {
		name := pathEntryName(p)
		depth := pathToDepth(p)

		entry := &c4m.Entry{
			Name:      name,
			Depth:     depth,
			Size:      -1, // null
			Timestamp: c4m.NullTimestamp(),
			// Mode stays 0 (null) for all entries. Directory-ness is
			// indicated by the trailing "/" in the name, not the mode.
		}
		m.AddEntry(entry)
	}

	m.SortEntries()
	if err := c4m.NewEncoder(os.Stdout).Encode(m); err != nil {
		fatalf("Error writing output: %v", err)
	}
}

// holdablePath reports whether a path can be a path in a c4m: relative to
// the tree, every component a name (none empty, "." or ".."). A trailing
// "/" marks a folder.
func holdablePath(p string) bool {
	for _, c := range strings.Split(strings.TrimSuffix(p, "/"), "/") {
		if c == "" || c == "." || c == ".." {
			return false
		}
	}
	return true
}

// refuseUnholdable names the paths a c4m can't hold, the first five and
// then how many more, and exits 1 with nothing written.
func refuseUnholdable(paths []string) {
	noun := "paths"
	if len(paths) == 1 {
		noun = "path"
	}
	fmt.Fprintf(os.Stderr, "Error: %d %s a c4m can't hold (absolute, or with an empty, . or .. component):\n", len(paths), noun)
	for i, p := range paths {
		if i == 5 {
			fmt.Fprintf(os.Stderr, "  and %d more\n", len(paths)-5)
			break
		}
		fmt.Fprintf(os.Stderr, "  %s\n", p)
	}
	fmt.Fprintf(os.Stderr, "Paths are relative to the tree, with no leading ./ (strip it with: sed 's|^\\./||').\n")
	os.Exit(1)
}

// refuseUncarriable names the paths a path list can't carry, quoted, the
// first five and then how many more, and exits 1 with nothing written.
func refuseUncarriable(paths []string) {
	noun := "paths"
	if len(paths) == 1 {
		noun = "path"
	}
	fmt.Fprintf(os.Stderr, "Error: %d %s a path list can't carry (a newline in the name, or a carriage return at its end):\n", len(paths), noun)
	for i, p := range paths {
		if i == 5 {
			fmt.Fprintf(os.Stderr, "  and %d more\n", len(paths)-5)
			break
		}
		fmt.Fprintf(os.Stderr, "  %q\n", p)
	}
	fmt.Fprintf(os.Stderr, "A path list is one name per line; the c4m itself carries these names.\n")
	os.Exit(1)
}

// pathToDepth returns the nesting depth for a full path.
func pathToDepth(fullPath string) int {
	clean := strings.TrimSuffix(fullPath, "/")
	return strings.Count(clean, "/")
}

// pathEntryName returns the bare name (last component) for a full path.
func pathEntryName(fullPath string) string {
	isDir := strings.HasSuffix(fullPath, "/")
	clean := strings.TrimSuffix(fullPath, "/")
	idx := strings.LastIndex(clean, "/")
	name := clean
	if idx >= 0 {
		name = clean[idx+1:]
	}
	if isDir {
		name += "/"
	}
	return name
}
