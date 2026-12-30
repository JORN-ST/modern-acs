package main

import (
	"os"
	"strings"
	"testing"
)

func TestBuildRPCEnvelope(t *testing.T) {
	for rpc, want := range map[string]string{
		"Reboot":             "<cwmp:Reboot>",
		"Download":           "<cwmp:Download>",
		"GetParameterValues": "Device.DeviceInfo.Manufacturer",
		"SetParameterValues": "home-net",
	} {
		payload := `{"names":["Device.DeviceInfo.Manufacturer"],"params":{"Device.WiFi.SSID.1.SSID":"home-net"},"url":"https://example.invalid/fw.bin"}`
		env, err := buildRPCEnvelope("27A71C-ONT-000000000001", rpc, payload)
		if err != nil || !strings.Contains(env, want) || !strings.Contains(env, "</soap:Envelope>") {
			t.Fatalf("%s: %v %s", rpc, err, env)
		}
	}
	if _, err := buildRPCEnvelope("x", "Bogus", ""); err == nil {
		t.Fatal("bogus rpc accepted")
	}
}

func TestGetValuesResponse(t *testing.T) {
	env := getValuesResponse("id1", map[string]string{"Device.DeviceInfo.Manufacturer": "libtrModern"})
	if !strings.Contains(env, "GetParameterValuesResponse") || !strings.Contains(env, "libtrModern") {
		t.Fatal(env)
	}
}

func TestBackupCommandAndTLS(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://acs@localhost/modern_acs")
	cmd := backupCommand()
	if !strings.Contains(strings.Join(cmd.Args, " "), "pg_dump") {
		t.Fatal(cmd.Args)
	}
	t.Setenv("TLS_CLIENT_CA", "")
	cfg, err := tlsConfigFromEnv()
	if cfg != nil || err != nil {
		t.Fatalf("cfg=%v err=%v", cfg, err)
	}
	t.Setenv("TLS_CLIENT_CA", "/nonexistent/ca.pem")
	if _, err := tlsConfigFromEnv(); err == nil {
		t.Fatal("missing CA accepted")
	}
	_ = os.Getenv
}
