package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("ACS_MODEL_TEST_DSN")
	if dsn == "" {
		t.Skip("ACS_MODEL_TEST_DSN is required for PostgreSQL integration tests")
	}
	t.Setenv("DATABASE_URL", dsn)
	s, err := NewStore(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.db.Close() })
	return s
}

func TestStore(t *testing.T) {
	s := newTestStore(t)
	d := s.Touch("ONT-1")
	if d.Sessions != 1 {
		t.Fatalf("sessions=%d", d.Sessions)
	}
	s.Touch("ONT-1")
	s.Enqueue("ONT-1", "GetParameterValues")
	devs := s.Devices()
	if len(devs) != 1 || devs[0].Sessions != 2 || len(devs[0].Queue) != 1 {
		t.Fatalf("devices=%+v", devs)
	}
}

func TestCwmpInform(t *testing.T) {
	s := newTestStore(t)
	previous := store
	t.Cleanup(func() { store = previous })
	store = s
	body := `<soap:Envelope><soap:Header><cwmp:ID>27A71C-ONT-000000000009</cwmp:ID></soap:Header><soap:Body><cwmp:Inform/></soap:Body></soap:Envelope>`
	req := httptest.NewRequest(http.MethodPost, "/cwmp", strings.NewReader(body))
	rec := httptest.NewRecorder()
	cwmpHandler(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "InformResponse") {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(s.Devices()) != 1 {
		t.Fatalf("devices=%d", len(s.Devices()))
	}
}

func TestCwmpGarbage(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/cwmp", strings.NewReader("xxx"))
	rec := httptest.NewRecorder()
	cwmpHandler(rec, req)
	if rec.Code != 400 {
		t.Fatalf("code=%d", rec.Code)
	}
}

func TestStatus(t *testing.T) {
	previous := store
	t.Cleanup(func() { store = previous })
	store = &Store{devices: make(map[string]*Device)}
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	statusHandler(rec, req)
	if !strings.Contains(rec.Body.String(), `"params":3832`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestProfiles(t *testing.T) {
	s := newTestStore(t)
	initProfiles(s.db)
	saveProfile(s.db, Profile{Name: "default", Settings: map[string]string{"a": "1"}})
	saveProfile(s.db, Profile{Name: "rtl960", MatchOUI: "27A71C", Settings: map[string]string{"a": "2", "b": "3"}})
	p, _ := profileForDevice(s.db, "27A71C-ONT-1B3EF291BF16")
	if p == nil || p.Name != "rtl960" || p.Settings["a"] != "2" {
		t.Fatalf("profile=%+v", p)
	}
	p2, _ := profileForDevice(s.db, "FFFFFF-ONT-000000000001")
	if p2 == nil || p2.Name != "default" {
		t.Fatalf("default=%+v", p2)
	}
}

func TestCrypto(t *testing.T) {
	t.Setenv("MODERN_ACS_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	enc := encryptValue("tajne-haslo-wifi")
	if enc == "tajne-haslo-wifi" || decryptValue(enc) != "tajne-haslo-wifi" {
		t.Fatalf("enc=%s", enc)
	}
	if !isSensitive("Device.WiFi.AccessPoint.1.Security.KeyPassphrase") {
		t.Fatal("sensitive detection")
	}
}

func TestTelemetryStruct(t *testing.T) {
	tel := Telemetry{Device: "27A71C-ONT-1", RSSI: -21.5, TxPower: 2.1, Temp: 48.0, Uptime: 86400, FEC: 12}
	if tel.RSSI > -15 || tel.Temp < 0 {
		t.Fatalf("telemetry=%+v", tel)
	}
}

func TestSerialFormat(t *testing.T) {
	for _, tc := range []struct {
		serial string
		want   bool
	}{
		{"27A71C-ONT-1B3EF291BF16", true},
		{"27A71C-ONT-123", false},
		{"27A71Z-ONT-1B3EF291BF16", false},
		{"", false},
	} {
		if got := validSerial(tc.serial); got != tc.want {
			t.Errorf("validSerial(%q) = %t, want %t", tc.serial, got, tc.want)
		}
	}
}
