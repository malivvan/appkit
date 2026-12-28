package appkit

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestViewInfoBindingReplacesTemplateData(t *testing.T) {
	app := &App{Name: "bound", Exit: true}
	view := &View{URL: "app://app/page.html", Width: 800, Height: 600}
	view.app = app
	view.Bind = map[string]any{
		"view.info": func() map[string]any {
			return map[string]any{
				"app":    app.Name,
				"url":    view.URL,
				"width":  view.Width,
				"height": view.Height,
				"exit":   app.Exit,
			}
		},
	}
	b, err := newBinding(view.Bind["view.info"])
	if err != nil {
		t.Fatalf("newBinding(view.info): %v", err)
	}
	val, err := b.fn("1", json.RawMessage(`[]`))
	if err != nil {
		t.Fatalf("call view.info: %v", err)
	}
	got, ok := val.(map[string]any)
	if !ok {
		t.Fatalf("view.info result = %T, want map[string]any", val)
	}
	want := map[string]any{
		"app":    "bound",
		"url":    "app://app/page.html",
		"width":  800,
		"height": 600,
		"exit":   true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("view.info = %#v, want %#v", got, want)
	}
}
