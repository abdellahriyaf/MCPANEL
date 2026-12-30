package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPersistMigrateAndPermissions(t *testing.T) {
	d := t.TempDir()
	legacy := map[string]User{"a": {Name: "a", Role: "owner", PassHash: "legacy-hash"}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(d, "users.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	if u, ok := s.Get("a"); !ok || u.Role != "owner" || u.PassHash != "legacy-hash" {
		t.Fatal("legacy user not imported", u, ok)
	}
	if err := s.Put(User{Name: "b", Role: "viewer", PassHash: "h"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if u, ok := s2.Get("b"); !ok || u.Role != "viewer" {
		t.Fatal("not persisted", u, ok)
	}
	if fi, err := os.Stat(filepath.Join(d, "panel.db")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("db perms: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(d, "users.json")); err != nil {
		t.Fatal("legacy recovery copy removed", err)
	}
}

func TestBrokenLegacyStoreIsNotIgnored(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "users.json"), []byte("{broken"), 0o600)
	if _, err := Open(d); err == nil {
		t.Fatal("corrupt legacy store must not be silently accepted")
	}
}

func TestConcurrentUserWrites(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			if err := s.Put(User{Name: string(rune('a' + n)), Role: "viewer", PassHash: "test-hash"}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < 20; i++ {
		if _, ok := s.Get(string(rune('a' + i))); !ok {
			t.Fatalf("missing concurrent user %d", i)
		}
	}
}

func TestProposalReplayExpiryAndPersistence(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := Proposal{ID: "p-1", Operation: "server.start", Target: "main", Parameters: json.RawMessage(`{}`), Requester: "claude", CreatedAt: now, ExpiresAt: now.Add(time.Minute)}
	if err := s.AddProposal(p); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Proposal("p-1")
	if err != nil || !ok || got.Status != "pending" {
		t.Fatal(got, ok, err)
	}
	got, changed, err := s.BeginProposalDecision("p-1", "owner", "executing", now)
	if err != nil || !changed || got.Status != "executing" {
		t.Fatal(got, changed, err)
	}
	if _, changed, err := s.BeginProposalDecision("p-1", "owner", "executing", now); err != nil || changed {
		t.Fatal("replay accepted", changed, err)
	}
	if err := s.FinishProposal("p-1", "approved", "started"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, ok, err = s.Proposal("p-1")
	if err != nil || !ok || got.Status != "approved" {
		t.Fatal(got, ok, err)
	}
}

func TestServerAndBackupRelationalIndex(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SyncServerRecords([]ServerRecord{{ID: "main", Name: "Main", Unit: "minecraft-main.service", Directory: "/srv/minecraft/main", Source: "config", Metadata: map[string]any{"mcVersion": "1.21.1"}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordBackup("main", "0123456789abcdef", map[string]any{"short": "01234567"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBackupRecord("0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
}

func TestManagedInstanceSaveIsTransactional(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	initial := []map[string]string{{"id": "old"}}
	oldRecord := ServerRecord{ID: "old", Name: "Old", Unit: "minecraft-old.service", Directory: "/srv/minecraft/old", Source: "managed", Metadata: map[string]any{"id": "old"}}
	if err := s.SaveManagedInstances(initial, []ServerRecord{oldRecord}); err != nil {
		t.Fatal(err)
	}
	before, found, err := s.GetSetting("managed_instances")
	if err != nil || !found {
		t.Fatalf("setting read: %v found=%v", err, found)
	}
	bad := []ServerRecord{
		{ID: "new-a", Name: "New A", Unit: "minecraft-shared.service", Directory: "/srv/minecraft/new-a", Source: "managed"},
		{ID: "new-b", Name: "New B", Unit: "minecraft-shared.service", Directory: "/srv/minecraft/new-b", Source: "managed"},
	}
	if err := s.SaveManagedInstances([]map[string]string{{"id": "new-a"}, {"id": "new-b"}}, bad); err == nil {
		t.Fatal("expected unique-unit conflict")
	}
	after, found, err := s.GetSetting("managed_instances")
	if err != nil || !found || string(after) != string(before) {
		t.Fatalf("failed transaction changed setting: before=%s after=%s err=%v", before, after, err)
	}
	if n, err := s.db.queryInt("SELECT COUNT(*) FROM servers WHERE id='old'"); err != nil || n != 1 {
		t.Fatalf("failed transaction changed server rows: count=%d err=%v", n, err)
	}
}

func TestSyncServerRecordsRemovesStaleRows(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	records := []ServerRecord{
		{ID: "main", Name: "Main", Unit: "minecraft-main.service", Directory: "/srv/minecraft/main", Source: "config"},
		{ID: "old", Name: "Old", Unit: "minecraft-old.service", Directory: "/srv/minecraft/old", Source: "managed"},
	}
	if err := s.SyncServerRecords(records); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncServerRecords(records[:1]); err != nil {
		t.Fatal(err)
	}
	if n, err := s.db.queryInt("SELECT COUNT(*) FROM servers WHERE id='old'"); err != nil || n != 0 {
		t.Fatalf("stale server row was not removed: count=%d err=%v", n, err)
	}
}

func TestTOTPSecretEncryptedAndReplayCounterPersists(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	secret := "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	if err := s.Put(User{Name: "mfa", Role: "owner", PassHash: "hash", TOTPEnabled: true, TOTPSecret: secret}); err != nil {
		t.Fatal(err)
	}
	stored, err := s.db.queryText("SELECT totp_secret FROM users WHERE name=?", "mfa")
	if err != nil {
		t.Fatal(err)
	}
	if stored == secret || !strings.HasPrefix(stored, totpCipherPrefix) {
		t.Fatalf("TOTP secret not encrypted at rest: %q", stored)
	}
	got, ok := s.Get("mfa")
	if !ok || got.TOTPSecret != secret {
		t.Fatalf("secret round trip: %+v %v", got, ok)
	}
	if ok, err := s.ConsumeTOTPStep("mfa", 1234); err != nil || !ok {
		t.Fatalf("first step should be consumed: %v %v", ok, err)
	}
	if ok, err := s.ConsumeTOTPStep("mfa", 1234); err != nil || ok {
		t.Fatalf("same step replay accepted: %v %v", ok, err)
	}
	if ok, err := s.ConsumeTOTPStep("mfa", 1233); err != nil || ok {
		t.Fatalf("older step accepted: %v %v", ok, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(d)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ok, err := s.ConsumeTOTPStep("mfa", 1234); err != nil || ok {
		t.Fatalf("replay survived restart: %v %v", ok, err)
	}
	if u, ok := s.Get("mfa"); !ok || u.TOTPSecret != secret {
		t.Fatal("encrypted secret did not survive restart")
	}
	keyInfo, err := os.Stat(filepath.Join(d, "totp.key"))
	if err != nil || keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("key permissions: %v %v", keyInfo, err)
	}
}

func TestTOTPKeySymlinkRejected(t *testing.T) {
	d := t.TempDir()
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(d, "totp.key")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(d); err == nil {
		t.Fatal("symlinked TOTP key accepted")
	}
}

func TestProposalPendingCapAndRequesterCooldown(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().UTC()
	mk := func(id, requester string) Proposal {
		return Proposal{ID: id, Operation: "server.start", Target: "main", Parameters: json.RawMessage(`{}`), Requester: requester, CreatedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
	}
	if err := s.AddProposal(mk("p0", "same-key")); err != nil {
		t.Fatal(err)
	}
	if err := s.AddProposal(mk("p1", "same-key")); !errors.Is(err, ErrProposalCooldown) {
		t.Fatalf("cooldown not enforced: %v", err)
	}
	for i := 1; i < maxPendingProposals; i++ {
		if err := s.AddProposal(mk(fmt.Sprintf("p%d", i), fmt.Sprintf("key-%d", i))); err != nil {
			t.Fatalf("proposal %d: %v", i, err)
		}
	}
	if err := s.AddProposal(mk("overflow", "another-key")); !errors.Is(err, ErrProposalLimit) {
		t.Fatalf("pending cap not enforced: %v", err)
	}
}

func TestLegacyPlaintextTOTPSecretIsEncryptedOnOpen(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	secret := "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	if err := s.Put(User{Name: "legacy", Role: "owner", PassHash: "hash", TOTPEnabled: true, TOTPSecret: secret}); err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-upgrade database row that stored the TOTP secret in plain text.
	if err := s.db.execArgs("UPDATE users SET totp_secret=? WHERE name=?", secret, "legacy"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(d)
	if err != nil {
		t.Fatalf("legacy DB did not migrate: %v", err)
	}
	defer s.Close()
	stored, err := s.db.queryText("SELECT totp_secret FROM users WHERE name=?", "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if stored == secret || !strings.HasPrefix(stored, totpCipherPrefix) {
		t.Fatalf("legacy plaintext secret was not encrypted: %q", stored)
	}
	if u, ok := s.Get("legacy"); !ok || u.TOTPSecret != secret {
		t.Fatal("migrated secret could not be decrypted")
	}
}

func TestConsumeTOTPStepIsAtomicAcrossConcurrentRequests(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Put(User{Name: "parallel", Role: "owner", PassHash: "hash", TOTPEnabled: true, TOTPSecret: "JBSWY3DPEHPK3PXP"}); err != nil {
		t.Fatal(err)
	}
	const workers = 24
	var wg sync.WaitGroup
	accepted := make(chan bool, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := s.ConsumeTOTPStep("parallel", 9999)
			accepted <- ok
			errs <- err
		}()
	}
	wg.Wait()
	close(accepted)
	close(errs)
	wins := 0
	for ok := range accepted {
		if ok {
			wins++
		}
	}
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if wins != 1 {
		t.Fatalf("expected exactly one accepted concurrent counter, got %d", wins)
	}
}

func TestEncryptedTOTPSecretFailsClosedWhenKeyIsLost(t *testing.T) {
	d := t.TempDir()
	s, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(User{Name: "protected", Role: "owner", PassHash: "hash", TOTPEnabled: true, TOTPSecret: "JBSWY3DPEHPK3PXP"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(d, "totp.key")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(d); err == nil || !strings.Contains(err.Error(), "decrypt") {
		t.Fatalf("store did not fail closed after key loss: %v", err)
	}
}
