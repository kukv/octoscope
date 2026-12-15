package api

import (
	"testing"
)

// Every archive opened stays in memory until octoscope exits, so without a
// bound a long session on large runs only ever grows.
func TestTheLogCacheStaysUnderTheAnswerLimit(t *testing.T) {
	n := limitAnswers(t)
	half := make([]byte, n/2)

	var c logCache
	c.put("first", half)
	c.put("second", half)
	c.put("second", half)
	for _, key := range []string{"first", "second"} {
		if _, ok := c.get(key); !ok {
			t.Errorf("%s is gone, want both kept: together they are exactly the limit", key)
		}
	}

	c.put("third", []byte("x"))
	for _, key := range []string{"first", "second"} {
		if _, ok := c.get(key); ok {
			t.Errorf("%s is kept, want it dropped: a third took the total past the limit", key)
		}
	}
	if _, ok := c.get("third"); !ok {
		t.Error("third is gone, want the newest kept")
	}
}
