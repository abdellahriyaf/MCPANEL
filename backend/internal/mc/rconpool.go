package mc

import (
	"net"
	"sync"
	"time"
)

// Minecraft logs every new RCON connection, so one is kept open per server and reused.
type rconSlot struct {
	mu       sync.Mutex // held while one caller uses the connection
	conn     net.Conn
	password string
}

var (
	rconMu    sync.Mutex
	rconSlots = map[string]*rconSlot{}
)

// pooledConn gives the connection back on Close; after any read or write error it is dropped.
type pooledConn struct {
	net.Conn
	slot   *rconSlot
	broken bool
}

func (p *pooledConn) Read(b []byte) (int, error) {
	n, err := p.Conn.Read(b)
	p.broken = p.broken || err != nil
	return n, err
}

func (p *pooledConn) Write(b []byte) (int, error) {
	n, err := p.Conn.Write(b)
	p.broken = p.broken || err != nil
	return n, err
}

func (p *pooledConn) Close() error {
	if p.broken {
		p.slot.conn = nil
		_ = p.Conn.Close()
	}
	p.slot.mu.Unlock()
	return nil
}

// borrowRCON returns a logged-in connection to addr. The caller must Close it.
func borrowRCON(addr, password string) (net.Conn, bool) {
	rconMu.Lock()
	slot := rconSlots[addr]
	if slot == nil {
		slot = &rconSlot{}
		rconSlots[addr] = slot
	}
	rconMu.Unlock()
	slot.mu.Lock()
	if slot.conn != nil {
		// A restarted server leaves a dead connection behind, so try it first.
		c := &pooledConn{Conn: slot.conn, slot: slot}
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if slot.password == password {
			if id, _, err := rconSend(c, 9, 2, "list"); err == nil && id == 9 {
				return c, true
			}
		}
		_ = slot.conn.Close()
		slot.conn = nil
	}
	raw, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		slot.mu.Unlock()
		return nil, false
	}
	c := &pooledConn{Conn: raw, slot: slot}
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if id, _, err := rconSend(c, 1, 3, password); err != nil || id != 1 {
		_ = raw.Close()
		slot.mu.Unlock()
		return nil, false
	}
	slot.conn, slot.password = raw, password
	return c, true
}
