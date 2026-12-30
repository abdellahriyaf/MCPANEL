package store

import "time"

// QueuedEffect is one effect waiting for an offline player's next login.
// The countdown starts only when it is applied in the game.
type QueuedEffect struct {
	ID        string    `json:"id"`
	ServerID  string    `json:"-"`
	UUID      string    `json:"uuid"`
	Name      string    `json:"name,omitempty"` // last known player name
	Effect    string    `json:"effect"`
	Seconds   int       `json:"seconds"`
	Level     int       `json:"level"`
	CreatedAt time.Time `json:"createdAt"`
	CreatedBy string    `json:"createdBy,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// AddQueuedEffect saves one effect for a player's next login.
func (s *Store) AddQueuedEffect(e QueuedEffect) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs(`INSERT INTO effect_queue(id,server_id,player_uuid,player_name,effect,seconds,level,created_at,created_by,error) VALUES(?,?,?,?,?,?,?,?,?,'')`,
		e.ID, e.ServerID, e.UUID, e.Name, e.Effect, e.Seconds, e.Level, e.CreatedAt.UTC().Format(time.RFC3339Nano), e.CreatedBy)
}

// QueuedEffects lists a player's waiting effects oldest first. An empty uuid
// lists every player of the server (used when someone logs in).
func (s *Store) QueuedEffects(serverID, uuid string) ([]QueuedEffect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.db.queryQueuedEffects(serverID, uuid)
	if out == nil {
		out = []QueuedEffect{}
	}
	return out, err
}

// DeleteQueuedEffect removes one waiting effect of a player. It reports whether
// anything was removed.
func (s *Store) DeleteQueuedEffect(serverID, uuid, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.execArgs(`DELETE FROM effect_queue WHERE id=? AND server_id=? AND player_uuid=?`, id, serverID, uuid); err != nil {
		return false, err
	}
	n, err := s.db.queryInt(`SELECT changes()`)
	return n > 0, err
}

// SetQueuedEffectError records why an effect could not be given; the entry
// stays visible so the owner can cancel it.
func (s *Store) SetQueuedEffectError(serverID, id, msg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return s.db.execArgs(`UPDATE effect_queue SET error=? WHERE id=? AND server_id=?`, msg, id, serverID)
}
