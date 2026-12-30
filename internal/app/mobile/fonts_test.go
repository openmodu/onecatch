package mobile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/keel/gio/font"
	"golang.org/x/image/font/gofont/goregular"
)

func TestLoadMobileStaticAndVariableFonts(t *testing.T) {
	dir := t.TempDir()
	ttfPath := filepath.Join(dir, "sample.ttf")
	if err := os.WriteFile(ttfPath, goregular.TTF, 0o600); err != nil {
		t.Fatalf("write sample font: %v", err)
	}

	staticFaces := loadStaticFaces(ttfPath, "Droid Sans Mono", "SF Mono")
	if len(staticFaces) != 2 {
		t.Fatalf("loadStaticFaces returned %d faces, want 2 aliases", len(staticFaces))
	}
	for i, ff := range staticFaces {
		if ff.Face.Face() == nil {
			t.Fatalf("static face %d (%+v) failed to parse lazily", i, ff.Font)
		}
	}

	varFaces := loadVariableFamily(ttfPath, "Google Sans", font.Regular)
	if len(varFaces) != 4 {
		t.Fatalf("loadVariableFamily returned %d weights, want 4", len(varFaces))
	}
	if varFaces[0].Face.Face() == nil {
		t.Fatalf("variable face failed to parse lazily")
	}
}
