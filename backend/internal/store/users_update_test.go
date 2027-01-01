package store

import (
	"testing"
	"time"
)

func TestTargetedUserUpdatesKeepOtherFields(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	secret := "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	if err := s.Put(User{Name: "owner", Role: "owner", PassHash: "owner-hash"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(User{Name: "helper", Role: "viewer", PassHash: "hash-1", TOTPEnabled: true, TOTPSecret: secret}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(User{Name: "viewer2", Role: "viewer", PassHash: "viewer-hash"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := s.SaveSession("token-helper", "helper", "viewer", "csrf", now, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ConsumeTOTPStep("helper", 100); err != nil || !ok {
		t.Fatalf("first code: %v %v", ok, err)
	}
	// Changing the password touches only its own columns (and signs out).
	if err := s.SetPassword("helper", "hash-2"); err != nil {
		t.Fatal(err)
	}
	u, ok := s.Get("helper")
	if !ok || u.PassHash != "hash-2" || u.Role != "viewer" || !u.TOTPEnabled || u.TOTPSecret != secret {
		t.Fatalf("password change touched other fields: %+v %v", u, ok)
	}
	if _, _, _, _, _, _, found, err := s.ReadSession("token-helper"); err != nil || found {
		t.Fatalf("password change left session: %v %v", found, err)
	}
	if ok, err := s.ConsumeTOTPStep("helper", 100); err != nil || ok {
		t.Fatalf("password change reset the used login code: %v %v", ok, err)
	}
	// A stale staff form must not erase a newer authenticator change.
	if err := s.SetTOTP("helper", "NEWSECRETNEWSECRET", true); err != nil {
		t.Fatal(err)
	}
	u, _ = s.Get("helper")
	if u.PassHash != "hash-2" || u.Role != "viewer" || !u.TOTPEnabled || u.TOTPSecret != "NEWSECRETNEWSECRET" {
		t.Fatalf("TOTP change touched other fields: %+v", u)
	}
	if ok, err := s.ConsumeTOTPStep("helper", 200); err != nil || !ok {
		t.Fatalf("code after new secret: %v %v", ok, err)
	}
	if err := s.UpdateStaffUser("helper", "staff", "hash-3", false); err != nil {
		t.Fatal(err)
	}
	u, ok = s.Get("helper")
	if !ok || u.PassHash != "hash-3" || u.Role != "staff" || !u.TOTPEnabled || u.TOTPSecret != "NEWSECRETNEWSECRET" {
		t.Fatalf("staff update touched authenticator: %+v %v", u, ok)
	}
	if ok, err := s.ConsumeTOTPStep("helper", 200); err != nil || ok {
		t.Fatalf("staff update reset the used login code: %v %v", ok, err)
	}
	// Explicit reset clears the authenticator and the saved login code.
	if ok, err := s.ConsumeTOTPStep("helper", 201); err != nil || !ok {
		t.Fatalf("code before reset: %v %v", ok, err)
	}
	if err := s.UpdateStaffUser("helper", "viewer", "hash-4", true); err != nil {
		t.Fatal(err)
	}
	u, ok = s.Get("helper")
	if !ok || u.PassHash != "hash-4" || u.Role != "viewer" || u.TOTPEnabled || u.TOTPSecret != "" {
		t.Fatalf("reset did not clear exactly two-step fields: %+v %v", u, ok)
	}
	if ok, err := s.ConsumeTOTPStep("helper", 201); err != nil || !ok {
		t.Fatalf("reset did not forget used codes: %v %v", ok, err)
	}
	// Turning two-step off changes only the authenticator.
	if err := s.SetTOTP("viewer2", "", false); err != nil {
		t.Fatal(err)
	}
	v, ok := s.Get("viewer2")
	if !ok || v.PassHash != "viewer-hash" || v.Role != "viewer" || v.TOTPEnabled || v.TOTPSecret != "" {
		t.Fatalf("turning two-step off touched other fields: %+v %v", v, ok)
	}
	// The staff form never edits an owner.
	if err := s.UpdateStaffUser("owner", "viewer", "hijack", true); err == nil {
		t.Fatal("staff update changed the owner")
	}
	o, ok := s.Get("owner")
	if !ok || o.Role != "owner" || o.PassHash != "owner-hash" || o.TOTPEnabled {
		t.Fatalf("owner changed: %+v %v", o, ok)
	}
	// Unknown accounts are refused, not silently ignored.
	for name, err := range map[string]error{
		"missing password": s.SetPassword("nobody", "x"),
		"missing totp":     s.SetTOTP("nobody", "secret", true),
		"missing staff":    s.UpdateStaffUser("nobody", "viewer", "x", false),
		"bad role":         s.UpdateStaffUser("viewer2", "owner", "x", false),
	} {
		if err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}
