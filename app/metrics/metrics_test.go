package metrics

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func testCave() (*Cave, *time.Time) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	c := NewCave()
	c.now = func() time.Time { return now }
	return c, &now
}

func scrape(c *Cave) string {
	rec := httptest.NewRecorder()
	c.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestServeAllGauges(t *testing.T) {
	c, now := testCave()
	assert.Empty(t, scrape(c), "no readings yet")

	for _, v := range []string{"30.385", "31.250", "20.635", "30.481", "30.327"} {
		c.Add("temp", v)
		*now = now.Add(10 * time.Second)
	}
	c.Add("targetTemp", "31")
	c.Add("heater", "0")
	c.Add("heater", "1")
	c.Add("light", "0")

	assert.Equal(t, `# TYPE cave_heater_on gauge
cave_heater_on 1
# TYPE cave_light_on gauge
cave_light_on 0
# TYPE cave_target_temperature_celsius gauge
cave_target_temperature_celsius 31
# TYPE cave_temperature_celsius gauge
cave_temperature_celsius 30.385
`, scrape(c), "the 20.635 outlier must not show")
}

func TestMedianUsesTheLastMinuteOnly(t *testing.T) {
	c, now := testCave()
	c.Add("temp", "10")
	c.Add("temp", "10")
	*now = now.Add(time.Minute)
	c.Add("temp", "30")
	c.Add("temp", "31")
	assert.Contains(t, scrape(c), "cave_temperature_celsius 30.5\n")

	*now = now.Add(2 * time.Minute)
	assert.Contains(t, scrape(c), "cave_temperature_celsius 31\n", "falls back to the last reading")
}

func TestStaleTopicDisappears(t *testing.T) {
	c, now := testCave()
	c.Add("temp", "30")
	c.Add("light", "1")
	*now = now.Add(5 * time.Minute)
	assert.Contains(t, scrape(c), "cave_temperature_celsius 30\n")

	c.Add("light", "1")
	*now = now.Add(time.Second)
	assert.Equal(t, "# TYPE cave_light_on gauge\ncave_light_on 1\n", scrape(c))

	c.Add("temp", "29")
	assert.Contains(t, scrape(c), "cave_temperature_celsius 29\n", "comes back with the first reading")
}

func TestBadPayloadIsIgnored(t *testing.T) {
	c, _ := testCave()
	c.Add("heater", "1")
	before := scrape(c)
	for _, v := range []string{"", "on", "NaN", "+Inf"} {
		c.Add("heater", v)
	}
	assert.Equal(t, before, scrape(c))
}
