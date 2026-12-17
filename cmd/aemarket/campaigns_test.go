package main

import (
	"bytes"
	"testing"
)

func TestParseCampaigns(t *testing.T) {
	c, err := parseCampaigns(envOf(nil), "")
	if err != nil || c.SMTP != nil || c.UnsubscribeSecret != nil || c.SESTopics != nil {
		t.Fatalf("nothing configured: %+v %v", c, err)
	}
	c, err = parseCampaigns(envOf(map[string]string{"AEMARKET_SMTP_HOST": "email-smtp.eu-central-1.amazonaws.com", "AEMARKET_SMTP_USER": "u", "AEMARKET_SMTP_PASSWORD": "p",
		"AEMARKET_SES_TOPIC_ARNS": "arn:aws:sns:eu-central-1:1:bounces, arn:aws:sns:eu-central-1:1:complaints"}), "key")
	if err != nil || c.SMTP == nil || c.SMTP.Port != 587 || len(c.SESTopics) != 2 || len(c.UnsubscribeSecret) != 32 {
		t.Fatalf("configured: %+v %v", c, err)
	}
	again, _ := parseCampaigns(envOf(nil), "key")
	other, _ := parseCampaigns(envOf(nil), "another key")
	if !bytes.Equal(again.UnsubscribeSecret, c.UnsubscribeSecret) || bytes.Equal(other.UnsubscribeSecret, c.UnsubscribeSecret) {
		t.Fatal("the derived secret is stable and depends on the key")
	}
	if _, err := parseCampaigns(envOf(map[string]string{"AEMARKET_UNSUBSCRIBE_SECRET": "short"}), ""); err == nil {
		t.Fatal("a short secret is refused")
	}
	if _, err := parseCampaigns(envOf(map[string]string{"AEMARKET_SES_TOPIC_ARNS": "bounces"}), ""); err == nil {
		t.Fatal("a topic that is not an ARN is refused")
	}
	if _, err := parseCampaigns(envOf(map[string]string{"AEMARKET_SMTP_HOST": "h", "AEMARKET_SMTP_USER": "u"}), ""); err == nil {
		t.Fatal("a user without a password is refused")
	}
}
