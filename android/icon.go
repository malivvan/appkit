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

// applyAndroidIcon replaces the generated launcher icons with the configured
// PNG icon when cfg.Package.Icon is set.
func applyAndroidIcon(cfg *Config, rootDir, projDir string) error {
	iconPath := cfg.Package.Icon
	if iconPath == "" {
		return nil
	}
	if !filepath.IsAbs(iconPath) {
		iconPath = filepath.Join(rootDir, iconPath)
	}
	data, err := os.ReadFile(iconPath)
	if err != nil {
		return fmt.Errorf("package.icon %q: %w", cfg.Package.Icon, err)
	}
	resDir := filepath.Join(projDir, "app", "src", "main", "res")
	for _, d := range androidIconDensities {
		scaled := appkit.ScaleIconPNG(data, d.size)
		if len(scaled) == 0 {
			return fmt.Errorf("package.icon %q: not a valid PNG image", cfg.Package.Icon)
		}
		for _, name := range []string{"ic_launcher.png", "ic_launcher_round.png"} {
			p := filepath.Join(resDir, d.dir, name)
			if err := os.WriteFile(p, scaled, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}
