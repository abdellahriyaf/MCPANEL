package store

import "testing"

func TestDeleteUser(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, u := range []User{{Name: "boss", PassHash: "x", Role: "owner"}, {Name: "guest", PassHash: "x", Role: "viewer"}} {
		if err := s.Put(u); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteUser("boss"); err == nil {
		t.Fatal("deleted the last owner")
	}
	if _, ok := s.Get("boss"); !ok {
		t.Fatal("owner missing")
	}
	if err := s.DeleteUser("guest"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("guest"); ok {
		t.Fatal("viewer still present")
	}
	if err := s.DeleteUser("guest"); err == nil {
		t.Fatal("expected no such user")
	}
}
