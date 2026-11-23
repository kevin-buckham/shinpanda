package web

import (
	"io/fs"
	"testing"
)

func TestOfflineEntryPoint(t *testing.T) {
	for _, name := range []string{"index.html", "app.js", "app.css", "court.css", "referee.png"} {
		if _, err := fs.ReadFile(Files, name); err != nil {
			t.Fatal(err)
		}
	}
}
