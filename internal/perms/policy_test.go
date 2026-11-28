package perms

import (
	"errors"
	"testing"
)

func TestPolicyEvaluate(t *testing.T) {
	user := NewUserRef("5511999999999@s.whatsapp.net")
	other := NewUserRef("5511888888888@s.whatsapp.net")

	allowAdmin := func() (bool, error) { return true, nil }
	denyAdmin := func() (bool, error) { return false, nil }
	failAdmin := func() (bool, error) { return false, errors.New("api down") }

	tests := []struct {
		name       string
		policy     Policy
		who        UserRef
		isGroup    bool
		admin      func() (bool, error)
		want       bool
		wantReason string
	}{
		{
			name:   "allow all",
			policy: Policy{AllowMode: ModeAll},
			who:    user,
			want:   true,
		},
		{
			name:   "allow all with deny exception",
			policy: Policy{AllowMode: ModeAll, DenyMode: ModeUsers, DenyUsers: []string{user.JID}},
			who:    user,
			want:   false,
		},
		{
			name:   "deny all with allow exception",
			policy: Policy{AllowMode: ModeNone, DenyMode: ModeAll, AllowUsers: []string{user.JID}},
			who:    user,
			want:   true,
		},
		{
			name:   "deny all blocks everyone else",
			policy: Policy{AllowMode: ModeNone, DenyMode: ModeAll, AllowUsers: []string{user.JID}},
			who:    other,
			want:   false,
		},
		{
			name:   "users mode",
			policy: Policy{AllowMode: ModeUsers, AllowUsers: []string{user.JID}},
			who:    user,
			want:   true,
		},
		{
			name:   "users mode rejects unlisted",
			policy: Policy{AllowMode: ModeUsers, AllowUsers: []string{user.JID}},
			who:    other,
			want:   false,
		},
		{
			name:    "admin mode allows group admin",
			policy:  Policy{AllowMode: ModeAdmin},
			who:     user,
			isGroup: true,
			admin:   allowAdmin,
			want:    true,
		},
		{
			name:    "admin mode rejects regular member",
			policy:  Policy{AllowMode: ModeAdmin},
			who:     user,
			isGroup: true,
			admin:   denyAdmin,
			want:    false,
		},
		{
			name:    "admin mode fails closed",
			policy:  Policy{AllowMode: ModeAdmin},
			who:     user,
			isGroup: true,
			admin:   failAdmin,
			want:    false,
		},
		{
			name:    "admin mode outside group",
			policy:  Policy{AllowMode: ModeAdmin},
			who:     user,
			isGroup: false,
			want:    false,
		},
		{
			name:   "none mode",
			policy: Policy{AllowMode: ModeNone},
			who:    user,
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			admin := tc.admin
			if admin == nil {
				admin = denyAdmin
			}
			got, reason, _ := tc.policy.Evaluate(tc.who, tc.isGroup, admin)
			if got != tc.want {
				t.Fatalf("allowed = %v, want %v (reason %s)", got, tc.want, reason)
			}
		})
	}
}

func TestPolicyNormalize(t *testing.T) {
	p := Policy{AllowUsers: []string{" 5511@s.whatsapp.net ", "5511@s.whatsapp.net", ""}}
	p.Normalize()
	if p.AllowMode != ModeNone || p.DenyMode != ModeNone {
		t.Fatalf("empty modes were not normalized: %+v", p)
	}
	if len(p.AllowUsers) != 1 || p.AllowUsers[0] != "5511@s.whatsapp.net" {
		t.Fatalf("allow users not normalized: %+v", p.AllowUsers)
	}
}

func TestUserRefMatchesIdentity(t *testing.T) {
	u := NewUserRef("5511999999999@s.whatsapp.net")
	if !u.Matches([]string{"5511999999999@lid"}) {
		t.Fatal("expected local-part match across JID forms")
	}
	if u.Matches([]string{"5511888888888@s.whatsapp.net"}) {
		t.Fatal("unexpected match")
	}
}

func TestPolicyValidate(t *testing.T) {
	bad := Policy{AllowMode: Mode("banana"), DenyMode: ModeNone}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected invalid allow mode")
	}
	bad = Policy{AllowMode: ModeAll, DenyMode: ModeAdmin}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected invalid deny mode")
	}
}
