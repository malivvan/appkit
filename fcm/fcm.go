// Package fcm sends Firebase Cloud Messaging (HTTP v1) messages from your
// server.
//
// It is a standalone Go module (github.com/malivvan/appkit/fcm), separate from
// the appkit library module, because the official FCM client depends on
// net/http, which the library module forbids (see `make check-imports`). The
// appkit Android client receives these messages through the opt-in
// `push: { fcm: true }` config section (AppkitPushService,
// Android.PushToken/FCMSubscribe).
package fcm

import (
	"context"
	"fmt"

	fcmv1 "google.golang.org/api/fcm/v1"
	"google.golang.org/api/option"
)

// Message describes an FCM message to send. Exactly one target must be set
// (Token, Topic or Condition). Notification fields are optional; use Data for
// data-only messages.
type Message struct {
	Token       string            // device registration token / Firebase Installation ID
	Topic       string            // topic name (without the "/topics/" prefix)
	Condition   string            // topic condition, e.g. "'foo' in topics && 'bar' in topics"
	Title       string            // notification title
	Body        string            // notification body
	Image       string            // optional notification image URL
	Data        map[string]string // custom key/value data
	ChannelID   string            // Android notification channel id
	ClickAction string            // Android click action
}

// Client wraps the FCM HTTP v1 API for one Firebase project.
type Client struct {
	svc       *fcmv1.Service
	projectID string
}

// NewClient builds a client authenticating with the provided service-account
// JSON credentials. Pass nil creds to use Application Default Credentials.
// projectID is the Firebase project id (e.g. "my-project").
func NewClient(ctx context.Context, projectID string, creds []byte, opts ...option.ClientOption) (*Client, error) {
	if len(creds) > 0 {
		opts = append([]option.ClientOption{option.WithCredentialsJSON(creds)}, opts...)
	}
	svc, err := fcmv1.NewService(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("fcm: new service: %w", err)
	}
	return &Client{svc: svc, projectID: projectID}, nil
}

// Send delivers msg to the Firebase project and returns the FCM message name
// ("projects/<id>/messages/<message_id>").
func (c *Client) Send(ctx context.Context, msg Message) (string, error) {
	if c.projectID == "" {
		return "", fmt.Errorf("fcm: project id is required")
	}
	if msg.Token == "" && msg.Topic == "" && msg.Condition == "" {
		return "", fmt.Errorf("fcm: one of Token, Topic or Condition is required")
	}
	m := &fcmv1.Message{
		Token:     msg.Token,
		Topic:     msg.Topic,
		Condition: msg.Condition,
		Data:      msg.Data,
	}
	if msg.Title != "" || msg.Body != "" || msg.Image != "" {
		m.Notification = &fcmv1.Notification{
			Title: msg.Title,
			Body:  msg.Body,
			Image: msg.Image,
		}
	}
	if msg.ChannelID != "" || msg.ClickAction != "" {
		m.Android = &fcmv1.AndroidConfig{
			Notification: &fcmv1.AndroidNotification{
				ChannelId:   msg.ChannelID,
				ClickAction: msg.ClickAction,
			},
		}
	}
	sent, err := c.svc.Projects.Messages.
		Send("projects/"+c.projectID, &fcmv1.SendMessageRequest{Message: m}).
		Context(ctx).
		Do()
	if err != nil {
		return "", fmt.Errorf("fcm: send: %w", err)
	}
	return sent.Name, nil
}
