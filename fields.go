package main

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// FieldRate counts model values successfully committed by /api/model-values.
// Buckets are 100 ms wide; windows have up to one bucket of quantization.
const fieldBucketWidth = 100 * time.Millisecond
const fieldBucketCount = 600

type fieldBucket struct {
	tick  int64
	count uint64
}

type fieldCounter struct {
	mu      sync.Mutex
	total   uint64
	buckets [fieldBucketCount]fieldBucket
}

type fieldRates struct {
	LastSecond uint64 `json:"last_second"`
	LastMinute uint64 `json:"last_minute"`
	Total      uint64 `json:"total"`
}

var fieldsSince = time.Now()
var committedFields fieldCounter

func (c *fieldCounter) add(elapsed time.Duration, count uint64) {
	if count == 0 || elapsed < 0 {
		return
	}
	tick := int64(elapsed / fieldBucketWidth)
	c.mu.Lock()
	defer c.mu.Unlock()
	b := &c.buckets[tick%fieldBucketCount]
	if b.tick != tick {
		*b = fieldBucket{tick: tick}
	}
	b.count += count
	c.total += count
}

func (c *fieldCounter) rates(elapsed time.Duration) fieldRates {
	tick := int64(elapsed / fieldBucketWidth)
	c.mu.Lock()
	defer c.mu.Unlock()
	r := fieldRates{Total: c.total}
	for _, b := range c.buckets {
		age := tick - b.tick
		if age >= 0 && age < fieldBucketCount {
			r.LastMinute += b.count
			if age < 10 {
				r.LastSecond += b.count
			}
		}
	}
	return r
}

func fieldRateHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(committedFields.rates(time.Since(fieldsSince)))
}
