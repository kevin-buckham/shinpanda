package sync

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// USBFile describes a .ktpack or .shinpanda-enroll file discovered on a USB drive.
type USBFile struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Kind      string `json:"kind"` // "ktpack" or "enroll"
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   int64  `json:"modTime"`
}

// USBDrive describes one mounted removable volume discovered on demand.
type USBDrive struct {
	Name  string    `json:"name"`
	Path  string    `json:"path"`
	Files []USBFile `json:"files"`
}

func scanDriveFiles(root string) []USBFile {
	const maxFiles = 100
	var files []USBFile
	dirs := []string{root, filepath.Join(root, "shinpanda")}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			lower := strings.ToLower(entry.Name())
			var kind string
			switch {
			case strings.HasSuffix(lower, ".ktpack"):
				kind = "ktpack"
			case strings.HasSuffix(lower, ".shinpanda-enroll"):
				kind = "enroll"
			default:
				continue
			}
			info, err := entry.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			files = append(files, USBFile{
				Name:      entry.Name(),
				Path:      filepath.Join(dir, entry.Name()),
				Kind:      kind,
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().UnixMilli(),
			})
			if len(files) >= maxFiles {
				break
			}
		}
		if len(files) >= maxFiles {
			break
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].ModTime > files[j].ModTime
	})
	return files
}
