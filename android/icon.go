package android

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/malivvan/appkit"
)

// androidIconDensities maps the generated launcher mipmap directories to their
// pixel sizes.
var androidIconDensities = []struct {
	dir  string
	size int
}{
	{"mipmap-mdpi", 48},
	{"mipmap-hdpi", 72},
	{"mipmap-xhdpi", 96},
	{"mipmap-xxhdpi", 144},
	{"mipmap-xxxhdpi", 192},
}

// androidIconFiles scales the launcher icon into the mipmaps, keyed by path
// relative to the Gradle project directory. When cfg.Package.Icon is empty the
// built-in appkit icon is used, matching the other platforms.
func androidIconFiles(cfg *Config, rootDir string) (map[string][]byte, error) {
	var (
		data  []byte
		err   error
		label string
	)
	if cfg.Package.Icon == "" {
		data = appkit.EmbeddedIcon()
		label = "built-in app icon"
	} else {
		label = fmt.Sprintf("package.icon %q", cfg.Package.Icon)
		iconPath := cfg.Package.Icon
		if !filepath.IsAbs(iconPath) {
			iconPath = filepath.Join(rootDir, iconPath)
		}
		data, err = os.ReadFile(iconPath)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
	}
	out := map[string][]byte{}
	for _, d := range androidIconDensities {
		scaled := appkit.ScaleIconPNG(data, d.size)
		if len(scaled) == 0 {
			return nil, fmt.Errorf("%s: not a valid PNG image", label)
		}
		for _, name := range []string{"ic_launcher.png", "ic_launcher_round.png"} {
			rel := filepath.ToSlash(filepath.Join("app", "src", "main", "res", d.dir, name))
			out[rel] = scaled
		}
	}
	return out, nil
}
