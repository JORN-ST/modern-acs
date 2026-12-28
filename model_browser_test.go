package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestModelBrowserInputAndRedaction(t *testing.T) {
	for _, raw := range []string{"", "device=x&prefix=Device", "device=x&prefix=Device..", "device=x&limit=0", "device=x&limit=101", "device=x&offset=-1", "device=x&group_offset=abc", "device=x%00"} {
		q, _ := url.ParseQuery(raw)
		if _, err := parseModelBrowse(q); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	q, _ := url.ParseQuery("device=example&prefix=Device.WiFi.&q=radio&limit=20&offset=2&group_offset=3")
	v, err := parseModelBrowse(q)
	if err != nil || v.Device != "example" || v.Prefix != "Device.WiFi." || v.Limit != 20 || v.Offset != 2 || v.GroupOffset != 3 {
		t.Fatalf("parse=%+v err=%v", v, err)
	}
	for _, path := range []string{"Device.WiFi.Security.KeyPassphrase", "Device.ManagementServer.Password", "Device.X.AccessToken", "Device.X.Credential", "Device.X.PIN"} {
		f := browserField(path, sql.NullString{String: "secret", Valid: true}, true)
		if !f.Redacted || f.Value != nil || f.Truncated {
			t.Errorf("not redacted: %+v", f)
		}
	}
	f := browserField("Device.X.Unclassified", sql.NullString{String: "enc:v1:opaque", Valid: true}, false)
	if !f.Redacted {
		t.Fatal("ciphertext leaked")
	}
	f = browserField("Device.ManagementServer.URL", sql.NullString{String: "https://user:password@example.invalid/", Valid: true}, false)
	if !f.Redacted || f.Value != nil {
		t.Fatal("URL credentials leaked")
	}
	f = browserField("Device.NAT.PortMapping.1.ExternalPort", sql.NullString{String: "443", Valid: true}, false)
	if f.Redacted {
		t.Fatal("ordinary PortMapping redacted")
	}
	f = browserField("Device.DeviceInfo.Empty", sql.NullString{String: "", Valid: true}, false)
	if f.Value == nil || *f.Value != "" {
		t.Fatal("empty confused with unknown")
	}
	f = browserField("Device.DeviceInfo.Null", sql.NullString{}, false)
	if f.Value != nil || f.Redacted {
		t.Fatal("unknown confused with redacted")
	}
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		r := httptest.NewRecorder()
		deviceModelHandler(r, httptest.NewRequest(method, "/api/device-model?device=x", nil))
		if r.Code != 405 {
			t.Errorf("method %s: %d", method, r.Code)
		}
	}
	r := httptest.NewRecorder()
	deviceModelHandler(r, httptest.NewRequest(http.MethodGet, "/api/device-model", nil))
	if r.Code != 400 {
		t.Fatalf("missing device status %d", r.Code)
	}
}

// A session-local temporary table shadows any existing permanent table.
// All fixture writes specifically target pg_temp; closing the connection drops
// the fixture. The test does not write to the real model_values table.
func TestModelBrowserPostgres(t *testing.T) {
	dsn := os.Getenv("ACS_MODEL_TEST_DSN")
	if dsn == "" {
		t.Skip("ACS_MODEL_TEST_DSN not supplied (isolated PostgreSQL integration)")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("open test database failed")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err = db.ExecContext(ctx, "CREATE TEMP TABLE model_values(device TEXT,param TEXT,value TEXT,PRIMARY KEY(device,param))"); err != nil {
		t.Fatal("create temporary fixture table failed", err)
	}
	fields := map[string]any{
		"Device.DeviceInfo.Manufacturer": "Acme", "Device.DeviceInfo.Empty": "", "Device.DeviceInfo.Unknown": nil, "Device.DeviceInfo.Long": strings.Repeat("ą", 2100),
		"Device.WiFi.Radio.1.Channel": "1", "Device.WiFi.Radio.2.Channel": "11", "Device.WiFi.Radio.10.Enabled": "true", "Device.WiFi.AccessPoint.1.Security.KeyPassphrase": "DO_NOT_EXPOSE",
		"Device.IP.Interface.1.IPv4Address.1.IPAddress": "192.0.2.1", "Device.Vendor_%_Group.Value": "literal", "Device.VendorXXGroup.Value": "not wildcard",
	}
	for path, value := range fields {
		if _, err = db.ExecContext(ctx, "INSERT INTO pg_temp.model_values VALUES($1,$2,$3)", "demo", path, value); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO pg_temp.model_values VALUES($1,$2,$3)", "other", "Device.Foreign.Value", "foreign"); err != nil {
		t.Fatal(err)
	}
	get := func(prefix, q string, limit, offset, groupOffset int) modelBrowseResponse {
		t.Helper()
		r, err := browseModel(ctx, db, modelBrowseQuery{Device: "demo", Prefix: prefix, Search: q, Limit: limit, Offset: offset, GroupOffset: groupOffset})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	root := get("Device.", "", 50, 0, 0)
	if root.GroupTotal != 5 || root.FieldTotal != 0 || len(root.Groups) != 5 {
		t.Fatalf("root=%+v", root)
	}
	if root.Groups[0].Prefix != "Device.DeviceInfo." {
		t.Fatalf("first group=%+v", root.Groups[0])
	}
	page := get("Device.", "", 2, 0, 2)
	if len(page.Groups) != 2 || page.GroupTotal != 5 {
		t.Fatalf("group pagination=%+v", page)
	}
	wifi := get("Device.WiFi.", "", 50, 0, 0)
	if wifi.GroupTotal != 2 || wifi.FieldTotal != 0 {
		t.Fatalf("wifi=%+v", wifi)
	}
	radio := get("Device.WiFi.Radio.", "", 50, 0, 0)
	if len(radio.Groups) != 3 || radio.Groups[0].Name != "1" || radio.Groups[1].Name != "2" || radio.Groups[2].Name != "10" {
		t.Fatalf("radio=%+v", radio)
	}
	search := get("Device.WiFi.", "channel", 1, 1, 0)
	if search.FieldTotal != 2 || len(search.Fields) != 1 || search.Fields[0].Path != "Device.WiFi.Radio.2.Channel" {
		t.Fatalf("search=%+v", search)
	}
	literal := get("Device.Vendor_%_Group.", "", 50, 0, 0)
	if literal.FieldTotal != 1 || *literal.Fields[0].Value != "literal" {
		t.Fatalf("literal prefix=%+v", literal)
	}
	info := get("Device.DeviceInfo.", "", 50, 0, 0)
	if info.FieldTotal != 4 {
		t.Fatalf("info=%+v", info)
	}
	values := map[string]modelField{}
	for _, f := range info.Fields {
		values[f.Path] = f
	}
	if v := values["Device.DeviceInfo.Long"]; !v.Truncated || v.Value == nil || len([]rune(*v.Value)) != maxModelValue {
		t.Fatal("long value cap failed")
	}
	if v := values["Device.DeviceInfo.Empty"]; v.Value == nil || *v.Value != "" {
		t.Fatal("empty value wrong")
	}
	if v := values["Device.DeviceInfo.Unknown"]; v.Value != nil {
		t.Fatal("unknown value wrong")
	}
	secret := get("Device.WiFi.AccessPoint.1.Security.", "", 50, 0, 0)
	raw, _ := json.Marshal(secret)
	if len(secret.Fields) != 1 || !secret.Fields[0].Redacted || strings.Contains(string(raw), "DO_NOT_EXPOSE") {
		t.Fatal("redaction failed")
	}
	empty, err := browseModel(ctx, db, modelBrowseQuery{Device: "missing", Limit: 50})
	if err != nil || empty.FieldTotal != 0 || empty.GroupTotal != 0 || empty.Groups == nil || empty.Fields == nil {
		t.Fatalf("missing result=%+v err=%v", empty, err)
	}
	previous := store
	store = &Store{db: db}
	defer func() { store = previous }()
	rec := httptest.NewRecorder()
	deviceModelHandler(rec, httptest.NewRequest("GET", "/api/device-model?device=demo&prefix=Device.WiFi.&q=channel", nil))
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"field_total":2`) {
		t.Fatalf("handler status %d body %s", rec.Code, rec.Body.String())
	}
}
