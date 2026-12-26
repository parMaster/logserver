package main

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/parMaster/logserver/app/metrics"
	"github.com/parMaster/logserver/app/queue"
	"github.com/parMaster/logserver/app/store"
	"github.com/stretchr/testify/assert"
)

func TestRetainedMessageIsStoredButNotServed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := store.NewSQLite(ctx, "file:"+t.TempDir()+"/test.db?mode=rwc")
	assert.NoError(t, err)
	s := &Service{Storer: db, cave: metrics.NewCave()}

	scrape := func() string {
		rec := httptest.NewRecorder()
		s.cave.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
		return rec.Body.String()
	}

	s.crocoCaveLogs(queue.Message{Topic: "croco/cave/temperature", Payload: "27.0", Retained: true})
	assert.Empty(t, scrape())

	s.crocoCaveLogs(queue.Message{Topic: "croco/cave/temperature", Payload: "28.5"})
	assert.Contains(t, scrape(), "cave_temperature_celsius 28.5\n")

	rows, err := db.Read("cave")
	assert.NoError(t, err)
	assert.Len(t, rows, 2)
}
