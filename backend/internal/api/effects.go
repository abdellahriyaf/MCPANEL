package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"regexp"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
	"mcpanel/internal/store"
)

var (
	queueIDRe = regexp.MustCompile(`^[a-f0-9]{24}$`)
	playerRe  = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)
)

// pickEffects turns an effect or potion choice into the list of effects to
// give. Every name and number is checked against this server's own list.
func pickEffects(reg *mc.Registry, kind, effect, potion string, seconds, level int) ([]mc.EffectApply, error) {
	if reg == nil || len(reg.Effects) == 0 {
		return nil, errors.New("effect data for this server is not loaded; the server's Minecraft version could not be detected")
	}
	check := func(id string, secs, lvl int) (mc.EffectApply, error) {
		id = mc.NormalizeID(id)
		e := reg.Effect(id)
		if e == nil {
			return mc.EffectApply{}, fmt.Errorf("this server does not have the effect %s", id)
		}
		if secs < 1 || secs > 1_000_000 {
			return mc.EffectApply{}, errors.New("effect time must be 1 to 1000000 seconds")
		}
		if lvl < 1 || lvl > 256 {
			return mc.EffectApply{}, errors.New("effect level must be 1 to 256")
		}
		if e.MaxLevel > 0 && lvl > e.MaxLevel {
			return mc.EffectApply{}, fmt.Errorf("%s goes up to level %d in vanilla", e.Name, e.MaxLevel)
		}
		return mc.EffectApply{Effect: id, Seconds: secs, Level: lvl}, nil
	}
	switch kind {
	case "effect":
		fx, err := check(effect, seconds, level)
		if err != nil {
			return nil, err
		}
		return []mc.EffectApply{fx}, nil
	case "potion":
		p := reg.Potion(mc.NormalizeID(potion))
		if p == nil {
			return nil, fmt.Errorf("this server does not have the potion %s", potion)
		}
		if len(p.Effects) == 0 {
			return nil, fmt.Errorf("the potion %s has no effects on this server, so it is not supported here", p.Name)
		}
		if len(p.Effects) > 16 {
			return nil, fmt.Errorf("the potion %s has more effects than the panel allows", p.Name)
		}
		out := make([]mc.EffectApply, 0, len(p.Effects))
		for _, fx := range p.Effects {
			e, err := check(fx.Effect, fx.Seconds, fx.Level)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	}
	return nil, errors.New("invalid effect request")
}

func newQueueID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// queueEffects stores one entry per effect for an offline player's next login.
func (s *Server) queueEffects(i config.Instance, uuid, name string, list []mc.EffectApply, actor string) ([]store.QueuedEffect, error) {
	if !playerRe.MatchString(name) {
		name = ""
	}
	added := []store.QueuedEffect{}
	for _, fx := range list {
		id, err := newQueueID()
		if err != nil {
			return added, errors.New("could not save the queued effect")
		}
		e := store.QueuedEffect{ID: id, ServerID: i.ID, UUID: uuid, Name: name, Effect: fx.Effect,
			Seconds: fx.Seconds, Level: fx.Level, CreatedAt: time.Now().UTC(), CreatedBy: actor}
		if err := s.Store.AddQueuedEffect(e); err != nil {
			return added, errors.New("could not save the queued effect")
		}
		added = append(added, e)
	}
	return added, nil
}

// RunEffectQueue checks waiting effects every 10 seconds until ctx is done.
// An effect is given once when its player is seen online; the countdown starts
// at that moment. Failures are recorded on the entry and not retried, so
// nothing is ever given twice.
func (s *Server) RunEffectQueue(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.ProcessEffectQueue()
		}
	}
}

// ProcessEffectQueue applies waiting effects for every player who is online
// now. It is exported so the command line and tests can run one pass.
func (s *Server) ProcessEffectQueue() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, i := range s.instances() {
		entries, err := s.Store.QueuedEffects(i.ID, "")
		if err != nil || len(entries) == 0 {
			continue
		}
		online, ok := mc.OnlinePlayers(i.Dir)
		if !ok || len(online) == 0 {
			continue
		}
		reg, err := s.loadRegistry(ctx, i)
		if err != nil {
			log.Printf("effect queue %s: %v", i.ID, err)
			continue
		}
		for _, e := range entries {
			if e.Error != "" {
				continue
			}
			if _, on := online[e.UUID]; !on {
				continue
			}
			reason := ""
			if reg == nil || len(reg.Effects) == 0 {
				reason = "effect data for this server is not loaded, so the effect could not be checked and was not given"
			} else if reg.Effect(e.Effect) == nil {
				reason = fmt.Sprintf("this server no longer has the effect %s, so it was not given", e.Effect)
			} else if e.Seconds < 1 || e.Seconds > 1_000_000 || e.Level < 1 || e.Level > 256 {
				reason = "the saved effect time or level is out of range"
			}
			if reason != "" {
				s.Store.SetQueuedEffectError(i.ID, e.ID, reason)
				s.Audit.Log("effect-queue", "player.effect", i.ID, "error", e.UUID+" "+e.Effect+": "+reason)
				continue
			}
			version := reg.MCVersion
			if version == "" {
				version = i.MCVersion
			}
			if err := mc.ApplyEffect(i.Dir, e.UUID, version, e.Effect, e.Seconds, e.Level); err != nil {
				s.Store.SetQueuedEffectError(i.ID, e.ID, err.Error())
				s.Audit.Log("effect-queue", "player.effect", i.ID, "error", e.UUID+" "+e.Effect)
				continue
			}
			// Remove only after the game confirmed the effect, so it is applied once.
			if _, err := s.Store.DeleteQueuedEffect(i.ID, e.UUID, e.ID); err != nil {
				log.Printf("effect queue %s: applied %s for %s but could not remove it: %v", i.ID, e.Effect, e.UUID, err)
				continue
			}
			s.Audit.Log("effect-queue", "player.effect", i.ID, "ok", e.UUID+" "+e.Effect)
		}
	}
}
