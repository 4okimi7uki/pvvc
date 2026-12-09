package slack

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Webhook の URL（シークレット）がエラーに出ないこと。
func TestSendErrorHidesWebhookURL(t *testing.T) {
	for name, webhook := range map[string]string{
		"つながらない":  "http://127.0.0.1:1/services/T000/B000/secret",
		"不正な URL": "http://[::1/services/T000/B000/secret",
	} {
		t.Run(name, func(t *testing.T) {
			c, err := New(webhook, "", "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err = c.post(ctx, map[string]string{"text": "hi"})
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Errorf("err = %v", err)
			}
		})
	}
}
