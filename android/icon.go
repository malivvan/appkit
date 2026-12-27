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

// androidIconFiles scales the configured PNG icon (cfg.Package.Icon) into the
// launcher mipmaps, keyed by path relative to the Gradle project directory.
// It returns nil when no icon is configured.
func androidIconFiles(cfg *Config, rootDir string) (map[string][]byte, error) {
	iconPath := cfg.Package.Icon
	if iconPath == "" {
		return nil, nil
	}
	if !filepath.IsAbs(iconPath) {
		iconPath = filepath.Join(rootDir, iconPath)
	}
	data, err := os.ReadFile(iconPath)
	if err != nil {
		return nil, fmt.Errorf("package.icon %q: %w", cfg.Package.Icon, err)
	}
	out := map[string][]byte{}
	for _, d := range androidIconDensities {
		scaled := appkit.ScaleIconPNG(data, d.size)
		if len(scaled) == 0 {
			return nil, fmt.Errorf("package.icon %q: not a valid PNG image", cfg.Package.Icon)
		}
		for _, name := range []string{"ic_launcher.png", "ic_launcher_round.png"} {
			rel := filepath.ToSlash(filepath.Join("app", "src", "main", "res", d.dir, name))
			out[rel] = scaled
		}
	}
	return out, nil
}
