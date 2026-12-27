// Command example is a minimal appkit app: it serves example/frontend at the
// app:// origin (rewritten to https://appkit.localhost/ on Android), exposes a
// couple of Go bindings, and shows how to handle a page event. It compiles for
// desktop and builds to an APK with the Android build tool
// (`go run ./cmd build` from the repository root).
package main

import (
	"embed"
	"encoding/json"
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

	app := &appkit.App{
		Name: "Appkit Example",
		FS:   sub,
		Exit: true,
		Bind: map[string]any{
			"api.ping": func() string { return "pong" },
			"api.echo": func(s string) string { return s },
		},
	}

	view := &appkit.View{URL: "app://app/index.html"}
	view.On("ready", func(args ...json.RawMessage) {
		// Page → Go event.
		log.Println("page ready, args:", len(args))
	})

	if err := app.Show(view); err != nil {
		log.Fatal(err)
	}
	if err := app.Wait(); err != nil {
		log.Fatal(err)
	}
}
