package processor

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// IsSWF reports whether the file name has a .swf extension (any case).
func IsSWF(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".swf")
}

// CollectSWF expands a list of paths: .swf files are taken as they are, folders are
// walked recursively. Duplicates are removed and the result is sorted by path.
// Unreadable subfolders are skipped.
func CollectSWF(paths []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			if IsSWF(p) {
				add(p)
			}
			continue
		}
		var found []string
		filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				// Skip hidden folders and macOS/Windows system folders.
				if path != p && (strings.HasPrefix(d.Name(), ".") || d.Name() == "$RECYCLE.BIN" || d.Name() == "System Volume Information") {
					return fs.SkipDir
				}
				return nil
			}
			// "._file.swf" are macOS metadata twins on USB drives, not video.
			if IsSWF(d.Name()) && !strings.HasPrefix(d.Name(), "._") && d.Type().IsRegular() {
				found = append(found, path)
			}
			return nil
		})
		sort.Strings(found)
		for _, f := range found {
			add(f)
		}
	}
	return out, nil
}

// TotalSize is the combined size of the files.
func TotalSize(files []string) int64 {
	var n int64
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil {
			n += fi.Size()
		}
	}
	return n
}
