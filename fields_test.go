package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestFieldRatesWindows(t *testing.T) {
	var c fieldCounter
	c.add(0, 3)
	c.add(900*time.Millisecond, 7)
	if got := c.rates(999 * time.Millisecond); got != (fieldRates{10, 10, 10}) {
		t.Fatalf("initial: %+v", got)
	}
	if got := c.rates(time.Second); got != (fieldRates{7, 10, 10}) {
		t.Fatalf("second expiry: %+v", got)
	}
	if got := c.rates(60 * time.Second); got != (fieldRates{0, 7, 10}) {
		t.Fatalf("minute expiry: %+v", got)
	}
	c.add(60*time.Second, 2)
	if got := c.rates(60 * time.Second); got != (fieldRates{2, 9, 12}) {
		t.Fatalf("ring wrap: %+v", got)
	}
	if got := c.rates(121 * time.Second); got != (fieldRates{0, 0, 12}) {
		t.Fatalf("idle: %+v", got)
	}
}

func TestFieldRatesConcurrent(t *testing.T) {
	var c fieldCounter
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				c.add(2*time.Second, 5)
				_ = c.rates(2 * time.Second)
			}
		}()
	}
	wg.Wait()
	if got := c.rates(2 * time.Second); got != (fieldRates{40000, 40000, 40000}) {
		t.Fatalf("concurrent: %+v", got)
	}
}

func TestFieldRateEndpoint(t *testing.T) {
	rec := httptest.NewRecorder()
	fieldRateHandler(rec, httptest.NewRequest(http.MethodGet, "/api/field-rate", nil))
	var rates fieldRates
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &rates) != nil || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	fieldRateHandler(rec, httptest.NewRequest(http.MethodPost, "/api/field-rate", nil))
	if rec.Code != 405 {
		t.Fatalf("POST code: %d", rec.Code)
	}
}
