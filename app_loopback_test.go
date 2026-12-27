package appkit

import "testing"

func TestLocalServerIsClosedAndStatusMessages(t *testing.T) {
	srv, base, err := startLocalServer(func(*contentRequest) *contentResponse {
		return &contentResponse{Body: []byte("ok"), MIME: "text/plain"}
	})
	if err != nil {
		t.Fatalf("startLocalServer: %v", err)
	}
	if base == "" {
		t.Fatal("startLocalServer returned empty base URL")
	}
	if srv.isClosed() {
		t.Fatal("fresh localServer reports closed")
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !srv.isClosed() {
		t.Fatal("localServer still reports open after Close")
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	cases := map[int]string{
		200: "OK",
		400: "Bad Request",
		404: "Not Found",
		405: "Method Not Allowed",
		418: "Status 418",
	}
	for code, want := range cases {
		if got := statusMessage(code); got != want {
			t.Errorf("statusMessage(%d) = %q, want %q", code, got, want)
		}
	}
}
