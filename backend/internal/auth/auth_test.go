package auth

import (
	"encoding/hex"
	"fmt"
	"testing"
	"time"
)

func TestPBKDF2Vector(t *testing.T) {
	got := hex.EncodeToString(pbkdf2([]byte("password"), []byte("salt"), 1, 32))
	if got != "120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b" {
		t.Fatal(got)
	}
}

func TestPasswordRoundTrip(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	h, _ := HashPassword("correct horse battery")
	if !VerifyPassword("correct horse battery", h) || VerifyPassword("wrong horse battery", h) {
		t.Fatal("verify failed")
	}
	if VerifyPassword("anything", "pbkdf2-sha256$100000$$") || VerifyPassword("anything", "pbkdf2-sha256$100000$YWJj$") {
		t.Fatal("malformed password hash accepted")
	}
}

func TestTOTPRFC6238(t *testing.T) {
	c, _ := TOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", time.Unix(59, 0))
	if c != "287082" {
		t.Fatal(c)
	}
	if !VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "287082", time.Unix(70, 0)) {
		t.Fatal("window")
	}
	if VerifyTOTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "28708x", time.Unix(70, 0)) {
		t.Fatal("non-numeric TOTP accepted")
	}
}

func TestLimiterAndSessions(t *testing.T) {
	l := NewLimiter()
	for i := 0; i < 5; i++ {
		l.Fail("k")
	}
	if !l.Blocked("k") {
		t.Fatal("not blocked")
	}
	m := NewManager()
	tok, s, err := m.Create("a", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := m.Get(tok); !ok || g.CSRF != s.CSRF {
		t.Fatal("session")
	}
	m.Delete(tok)
	if _, ok := m.Get(tok); ok {
		t.Fatal("not deleted")
	}
}

func TestLimiterBoundsRememberedKeys(t *testing.T) {
	l := NewLimiter()
	for i := 0; i < 5000; i++ {
		l.Fail(fmt.Sprintf("key-%d", i))
	}
	l.mu.Lock()
	n := len(l.m)
	l.mu.Unlock()
	if n > 4096 {
		t.Fatalf("limiter grew to %d entries", n)
	}
}

func TestTOTPStepMatchingReturnsCounter(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	now := time.Unix(90, 0)
	code, err := TOTP(secret, time.Unix(60, 0))
	if err != nil {
		t.Fatal(err)
	}
	step, ok := MatchTOTPStep(secret, code, now)
	if !ok || step != 2 {
		t.Fatalf("matched step=%d ok=%v", step, ok)
	}
	if _, ok := MatchTOTPStep(secret, "12x456", now); ok {
		t.Fatal("nonnumeric code matched")
	}
}
