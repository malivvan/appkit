package fcm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	fcmv1 "google.golang.org/api/fcm/v1"
	"google.golang.org/api/option"
)

func TestSendValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := (&Client{}).Send(ctx, Message{Token: "t"}); err == nil {
		t.Fatal("expected error for missing project id")
	}
	c := &Client{projectID: "demo"}
	if _, err := c.Send(ctx, Message{}); err == nil {
		t.Fatal("expected error for missing target")
	}
}

func TestSendBuildsRequest(t *testing.T) {
	var path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"projects/demo/messages/abc123"}`)
	}))
	defer srv.Close()

	ctx := context.Background()
	svc, err := fcmv1.NewService(ctx, option.WithEndpoint(srv.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{svc: svc, projectID: "demo"}
	name, err := c.Send(ctx, Message{
		Token:       "tok",
		Title:       "Hi",
		Body:        "There",
		Data:        map[string]string{"k": "v"},
		ChannelID:   "appkit_default",
		ClickAction: "OPEN",
	})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if name != "projects/demo/messages/abc123" {
		t.Fatalf("name = %q", name)
	}
	if path == "" || !contains(path, "projects/demo") {
		t.Fatalf("unexpected request path %q", path)
	}
	var decoded struct {
		Message struct {
			Token        string            `json:"token"`
			Data         map[string]string `json:"data"`
			Notification struct {
				Title string `json:"title"`
				Body  string `json:"body"`
			} `json:"notification"`
			Android struct {
				Notification struct {
					ChannelID   string `json:"channelId"`
					ClickAction string `json:"clickAction"`
				} `json:"notification"`
			} `json:"android"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("decode request body: %v\n%s", err, body)
	}
	if decoded.Message.Token != "tok" || decoded.Message.Data["k"] != "v" {
		t.Fatalf("unexpected message body: %s", body)
	}
	if decoded.Message.Notification.Title != "Hi" || decoded.Message.Notification.Body != "There" {
		t.Fatalf("unexpected notification: %s", body)
	}
	if decoded.Message.Android.Notification.ChannelID != "appkit_default" ||
		decoded.Message.Android.Notification.ClickAction != "OPEN" {
		t.Fatalf("unexpected android config: %s", body)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
