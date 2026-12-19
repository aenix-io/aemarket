package service

import (
	"fmt"
	"log/slog"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Start warming's queue is kept in the data: a person's StartQueued is the
// day they entered it, and from then on they stay in it until worked. The
// view picks the day's new people; KeepStartQueue writes them down, once a
// day, so a restart, a re-derive or the next day's research batch never
// takes them out. Design: docs/design/sales.md, "Start warming".

// WarmActor is who the queue's commits are by.
const WarmActor = "aemarket"

// StartQueueResult is what one KeepStartQueue wrote.
type StartQueueResult struct {
	// Queued are the day's new people written down; Seeded the people of
	// today's list from before the queue, which the first run keeps.
	Queued int `json:"queued"`
	Seeded int `json:"seeded"`
}

// KeepStartQueue writes down the day's new people of Start warming. The
// first run, on data where nobody is queued yet, also queues today's list
// as the research batch gave it (seedStartQueue).
func (s *Service) KeepStartQueue() (StartQueueResult, error) {
	var res StartQueueResult
	v := s.View()
	seed := map[string]string{}
	if !s.warmSeeded.Load() && !anyQueued(v) {
		seed = seedStartQueue(v)
	}
	today := v.Today.Date
	if len(v.Today.StartNew) == 0 && len(seed) == 0 {
		s.warmSeeded.Store(true)
		return res, nil
	}
	err := s.store.UpdateTx(WarmActor, "start warming queue for "+today, func(tx *store.Tx) (store.Change, error) {
		res = StartQueueResult{}
		stamp := map[string]string{}
		for id, day := range seed {
			stamp[id] = day
		}
		for _, id := range v.Today.StartNew {
			if _, ok := stamp[id]; !ok {
				stamp[id] = today
			}
		}
		var ch store.Change
		for _, p := range tx.Data.People {
			day, ok := stamp[p.ID]
			// Someone may have queued or worked the person meanwhile.
			if !ok || p.StartQueued != "" {
				continue
			}
			p.StartQueued = day
			ch.People = append(ch.People, p)
			if _, seeded := seed[p.ID]; seeded {
				res.Seeded++
			} else {
				res.Queued++
			}
		}
		if len(seed) > 0 {
			tx.Summary = fmt.Sprintf("start warming queue for %s: %d new, %d seeded", today, res.Queued, res.Seeded)
		}
		return ch, nil
	})
	if err == nil {
		s.warmSeeded.Store(true)
	}
	return res, err
}

func anyQueued(v model.View) bool {
	for _, p := range v.People {
		if p.StartQueued != "" {
			return true
		}
	}
	for _, p := range v.Excluded {
		if p.StartQueued != "" {
			return true
		}
	}
	return false
}

// seedStartQueue is the list Start warming showed today before the queue
// was kept: the cold people of today's research batch. The first run
// queues them, so nobody shown today drops out when the queue takes over.
func seedStartQueue(v model.View) map[string]string {
	out := map[string]string{}
	for _, id := range model.BatchStartPeople(v) {
		out[id] = v.Today.Date
	}
	return out
}

// keepStartQueueQuietly runs KeepStartQueue from the loop, logging a
// failure; the next tick tries again.
func (s *Service) keepStartQueueQuietly() {
	if res, err := s.KeepStartQueue(); err != nil {
		slog.Warn("sales: keeping the start warming queue failed; will retry", "err", err)
	} else if res.Queued+res.Seeded > 0 {
		slog.Info("sales: start warming queue kept", "queued", res.Queued, "seeded", res.Seeded)
	}
}
