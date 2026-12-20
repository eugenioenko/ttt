package symbolserver

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/symbolindex"
)

type implementationCache struct {
	dir         string
	records     []symbolindex.Record
	updates     <-chan []symbolindex.Record
	nextRefresh time.Time
}

func (s *server) hasImplementationCache() bool {
	if s.implementationIndex.dir == "" || len(s.roots) == 0 {
		return false
	}
	info, err := os.Stat(symbolindex.StorePath(s.implementationIndex.dir, s.roots))
	return err == nil && info.Mode().IsRegular()
}

func (c *implementationCache) applyUpdates() {
	for c.updates != nil {
		select {
		case records, ok := <-c.updates:
			if !ok {
				c.updates = nil
				return
			}
			c.records = records
		default:
			return
		}
	}
}

func (s *server) refreshImplementations(ctx context.Context) {
	c := &s.implementationIndex
	c.applyUpdates()
	if c.dir == "" || c.updates != nil || time.Now().Before(c.nextRefresh) || len(s.roots) == 0 {
		return
	}
	c.nextRefresh = time.Now().Add(time.Minute)
	roots := slices.Clone(s.roots)
	path := symbolindex.StorePath(c.dir, roots)
	updates := make(chan []symbolindex.Record, 2)
	c.updates = updates
	go func() {
		defer close(updates)
		store, _ := symbolindex.Load(path)
		if cached := store.Records(); len(cached) != 0 {
			updates <- cached
		}
		if stats, err := symbolindex.Scan(ctx, roots, store, nil); err == nil {
			updates <- store.Records()
			if stats.Changed {
				_ = store.Save(path)
			}
		}
	}()
}
