//go:build !cgo

package store

import (
	"errors"
	"time"
)

type sqliteDB struct{}

var errNotFound = errors.New("not found")

func openSQLite(string) (*sqliteDB, error) {
	return nil, errors.New("SQLite requires a build with cgo and the system SQLite development library")
}
func (*sqliteDB) close() error                  { return nil }
func (*sqliteDB) exec(string) error             { return errors.New("SQLite unavailable without cgo") }
func (*sqliteDB) execArgs(string, ...any) error { return errors.New("SQLite unavailable without cgo") }
func (*sqliteDB) queryInt(string, ...any) (int64, error) {
	return 0, errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) queryText(string, ...any) (string, error) {
	return "", errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) querySession(string) (string, string, string, time.Time, time.Time, time.Time, bool, error) {
	return "", "", "", time.Time{}, time.Time{}, time.Time{}, false, errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) queryUserSecrets() ([]userSecretRow, error) {
	return nil, errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) queryUser(string) (User, error) {
	return User{}, errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) queryProposal(string) (Proposal, error) {
	return Proposal{}, errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) queryProposals() ([]Proposal, error) {
	return nil, errors.New("SQLite unavailable without cgo")
}
func (*sqliteDB) queryQueuedEffects(string, string) ([]QueuedEffect, error) {
	return nil, errors.New("SQLite unavailable without cgo")
}
