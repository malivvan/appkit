//go:build !android

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	android "github.com/malivvan/appkit/android"
)

func newInitCmd() *cobra.Command {
	var name, appID string
	var scaffold, force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write appkit.yml (optionally scaffold main.go and frontend/)",
		Long: `Write a default appkit.yml in the current directory.

With --scaffold, also create a minimal main.go and frontend/index.html that
compile for desktop and Android. Use --force to overwrite an existing
appkit.yml.`,
		Example: `  appkit init
  appkit init --name "My App" --app-id com.example.myapp --scaffold`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return runInit(name, appID, scaffold, force)
		},
	}
	f := cmd.Flags()
	f.StringVar(&name, "name", "", "app name")
	f.StringVar(&appID, "app-id", "", "application id (reverse-DNS, e.g. com.example.myapp)")
	f.BoolVar(&scaffold, "scaffold", false, "also scaffold main.go and frontend/index.html")
	f.BoolVar(&force, "force", false, "overwrite an existing appkit.yml")
	return cmd
}

func runInit(name, appID string, scaffold, force bool) error {
	if _, err := os.Stat(configFile); err == nil && !force {
		return fmt.Errorf("%s already exists (use --force to overwrite)", configFile)
	}
	cfg := android.Default()
	if name != "" {
		cfg.Name = name
	}
	if appID != "" {
		cfg.AppID = appID
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := cfg.Save(configFile); err != nil {
		return err
	}
	Section("appkit init")
	Success(fmt.Sprintf("wrote %s %s", Cyan(configFile),
		Dim(fmt.Sprintf("(app_id=%s, %s, minSdk=%d targetSdk=%d compileSdk=%d)",
			cfg.AppID, strings.Join(cfg.ABIs, ","), cfg.MinSDK, cfg.TargetSDK, cfg.CompileSDK))))

	if scaffold {
		if err := writeScaffold(cfg); err != nil {
			return err
		}
		Success("scaffolded " + Cyan("main.go") + " and " + Cyan("frontend/index.html"))
	}
	Section("Next steps")
	Step(Cyan("appkit doctor --fix --yes") + Dim("  ensure the toolchain"))
	Step(Cyan("appkit perm add camera location") + Dim("  pick permissions"))
	Step(Cyan("appkit build") + Dim("  build the APK (arm64-v8a)"))
	Step(Cyan("appkit pack --format all") + Dim("  release APK + desktop packages"))
	Step(Cyan("appkit run") + Dim("  install and launch on a device"))
	return nil
}

func writeScaffold(cfg *android.Config) error {
	if _, err := os.Stat("main.go"); err == nil {
		return errors.New("main.go already exists; refusing to overwrite")
	}
	mainGo := fmt.Sprintf(`package main

import (
	"embed"
	"io/fs"
	"log"

	"github.com/malivvan/appkit"
)

//go:embed frontend
var frontend embed.FS

func main() {
	sub, err := fs.Sub(frontend, "frontend")
	if err != nil {
		log.Fatal(err)
	}
	app := &appkit.App{Name: %q, FS: sub, Exit: true}
	view := &appkit.View{URL: "app://app/index.html"}
	if err := app.Show(view); err != nil {
		log.Fatal(err)
	}
	if err := app.Wait(); err != nil {
		log.Fatal(err)
	}
}
`, cfg.Name)
	if err := os.WriteFile("main.go", []byte(mainGo), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll("frontend", 0o755); err != nil {
		return err
	}
	html := `<!doctype html>
<html>
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>` + cfg.Name + `</title></head>
<body>
<h1>` + cfg.Name + `</h1>
<p id="status">Loading…</p>
<script>
if (window.__appkitbridge__ && window.__appkitbridge__.platform) {
  document.getElementById('status').textContent = 'Running on ' + window.__appkitbridge__.platform();
} else {
  document.getElementById('status').textContent = 'Running on desktop';
}
</script>
</body>
</html>
`
	return os.WriteFile(filepath.Join("frontend", "index.html"), []byte(html), 0o644)
}
