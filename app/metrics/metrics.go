// Package metrics keeps the latest cave readings and serves them in the
// Prometheus text format.
package metrics

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// medianWindow is how far back readings count towards a median
	medianWindow = time.Minute
	// staleAfter hides a gauge whose topic went silent, so an offline
	// device leaves a gap instead of a flat line at its last value
	staleAfter = 5 * time.Minute
)

type gauge struct {
	topic  string // store.Data topic
	name   string
	median bool // report the median of medianWindow, not the last reading
}

var gauges = []gauge{
	{topic: "heater", name: "cave_heater_on"},
	{topic: "light", name: "cave_light_on"},
	{topic: "targetTemp", name: "cave_target_temperature_celsius"},
	// the probe now and then sends a single reading that is ~10 degrees off
	{topic: "temp", name: "cave_temperature_celsius", median: true},
}

type reading struct {
	at    time.Time
	value float64
}

// Cave holds the recent readings of every cave topic. It is safe for concurrent use.
type Cave struct {
	mx       sync.Mutex
	readings map[string][]reading // by topic, oldest first
	now      func() time.Time
}

func NewCave() *Cave {
	return &Cave{readings: map[string][]reading{}, now: time.Now}
}

// Add records a reading. A payload that is not a finite number is ignored.
func (c *Cave) Add(topic, payload string) {
	v, err := strconv.ParseFloat(strings.TrimSpace(payload), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}

	c.mx.Lock()
	defer c.mx.Unlock()
	now := c.now()
	recent := slices.DeleteFunc(c.readings[topic], func(r reading) bool {
		return now.Sub(r.at) >= medianWindow
	})
	c.readings[topic] = append(recent, reading{at: now, value: v})
}

// value returns what the gauge shows now, or false when its topic is stale
func (c *Cave) value(g gauge) (float64, bool) {
	c.mx.Lock()
	defer c.mx.Unlock()

	rs := c.readings[g.topic]
	if len(rs) == 0 {
		return 0, false
	}
	now, last := c.now(), rs[len(rs)-1]
	if now.Sub(last.at) > staleAfter {
		return 0, false
	}
	if !g.median {
		return last.value, true
	}

	var vals []float64
	for _, r := range rs {
		if now.Sub(r.at) < medianWindow {
			vals = append(vals, r.value)
		}
	}
	if len(vals) == 0 {
		return last.value, true
	}
	slices.Sort(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 1 {
		return vals[mid], true
	}
	return (vals[mid-1] + vals[mid]) / 2, true
}

// ServeHTTP writes the current gauges in the Prometheus text format
func (c *Cave) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	for _, g := range gauges {
		v, ok := c.value(g)
		if !ok {
			continue
		}
		if _, err := fmt.Fprintf(w, "# TYPE %s gauge\n%s %s\n", g.name, g.name, strconv.FormatFloat(v, 'f', -1, 64)); err != nil {
			log.Printf("[ERROR] failed to write metrics: %v", err)
			return
		}
	}
}
