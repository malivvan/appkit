package fcm

import (
	"context"
	"testing"

	"google.golang.org/api/option"
)

func TestNewClient(t *testing.T) {
	ctx := context.Background()
	c, err := NewClient(ctx, "my-project", nil, option.WithoutAuthentication())
	if err != nil {
		t.Fatalf("NewClient without credentials: %v", err)
	}
	if c.projectID != "my-project" {
		t.Fatalf("projectID = %q", c.projectID)
	}
	if _, err := NewClient(ctx, "my-project", []byte("not valid json")); err == nil {
		t.Fatal("NewClient with invalid credentials should fail")
	}
}
