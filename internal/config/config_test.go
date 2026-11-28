package config

import (
	"testing"
	"time"
)

func TestNormalizeJID(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "5511999999999", want: "5511999999999@s.whatsapp.net"},
		{in: "+55 (11) 99999-9999", want: "5511999999999@s.whatsapp.net"},
		{in: "5511999999999@s.whatsapp.net", want: "5511999999999@s.whatsapp.net"},
		{in: "ABC123@lid", want: "abc123@lid"},
		{in: "", wantErr: true},
		{in: "123", wantErr: true},
		{in: "@s.whatsapp.net", wantErr: true},
	}
	for _, tc := range tests {
		got, err := NormalizeJID(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("NormalizeJID(%q) expected error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("NormalizeJID(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeJID(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSameIdentity(t *testing.T) {
	if !SameIdentity("5511999999999@s.whatsapp.net", "5511999999999@lid") {
		t.Fatal("expected same numeric identity")
	}
	if SameIdentity("5511999999999@s.whatsapp.net", "5511888888888@s.whatsapp.net") {
		t.Fatal("unexpected identity match")
	}
	if SameIdentity("", "5511999999999@s.whatsapp.net") {
		t.Fatal("empty identity must not match")
	}
}

func validConfig() *Config {
	return &Config{
		Addr:           ":8080",
		DBPath:         "/tmp/test.db",
		LogFormat:      "text",
		AdminIDs:       []string{"5511999999999"},
		WebhookMaxBody: 2 << 20,
		WuzAPI:         WuzAPIConfig{URL: "http://wuzapi:8080", Token: "token", Timeout: time.Second},
		AI:             AIConfig{BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini", Timeout: time.Second},
		Web:            WebConfig{Enabled: false, Addr: ":8081", SessionTTL: time.Hour},
	}
}

func TestValidate(t *testing.T) {
	cfg := validConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if len(cfg.AdminIDs) != 1 || cfg.AdminIDs[0] != "5511999999999@s.whatsapp.net" {
		t.Fatalf("admin was not normalized: %+v", cfg.AdminIDs)
	}
}

func TestValidateRequiresMandatoryFields(t *testing.T) {
	cfg := validConfig()
	cfg.WuzAPI.URL = ""
	cfg.WuzAPI.Token = ""
	cfg.AdminIDs = nil
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateWebPassword(t *testing.T) {
	cfg := validConfig()
	cfg.Web.Enabled = true
	cfg.Web.Password = "short"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected short password rejection")
	}
	cfg.Web.Password = "long-enough-password"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid web config: %v", err)
	}
}

func TestValidateRejectsSamePanelAddr(t *testing.T) {
	cfg := validConfig()
	cfg.Web.Enabled = true
	cfg.Web.Password = "long-enough-password"
	cfg.Web.Addr = cfg.Addr
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected same address rejection")
	}
}

func TestSameIdentityWithDeviceSuffix(t *testing.T) {
	// LID JIDs from WuzAPI may include a device suffix like ":88".
	if !SameIdentity("5522981521036@s.whatsapp.net", "5522981521036:88@lid") {
		t.Fatal("expected same identity despite device suffix")
	}
	if !SameIdentity("5522981521036:88@lid", "5522981521036@s.whatsapp.net") {
		t.Fatal("expected same identity despite device suffix (reversed)")
	}
	// Different numbers must not match.
	if SameIdentity("5522981521036@s.whatsapp.net", "5511999999999:88@lid") {
		t.Fatal("unexpected identity match")
	}
}
