package main

// CWMP RPC handling beyond Inform: Get/SetParameterValues against stored
// model values, queued Download/Reboot/Get/Set delivered on the next
// Inform, profile application, TimescaleDB backup via pg_dump and
// optional mutual TLS client-certificate verification.

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
)

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func envelope(id, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` +
		`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/" xmlns:cwmp="urn:dslforum-org:cwmp-1-0">` +
		`<soap:Header><cwmp:ID soap:mustUnderstand="1">` + xmlEscape(id) + `</cwmp:ID></soap:Header>` +
		`<soap:Body>` + body + `</soap:Body></soap:Envelope>`
}

// buildRPCEnvelope renders a queued ACS->CPE RPC. payload is JSON:
// {"params":{"Device...":"value"}} for Set, {"names":[...]} for Get,
// {"url":"...","file_type":"1 Firmware Upgrade Image"} for Download.
func buildRPCEnvelope(id, rpc, payload string) (string, error) {
	var p struct {
		Params   map[string]string `json:"params"`
		Names    []string          `json:"names"`
		URL      string            `json:"url"`
		FileType string            `json:"file_type"`
	}
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), &p); err != nil {
			return "", err
		}
	}
	switch rpc {
	case "Reboot":
		return envelope(id, `<cwmp:Reboot><CommandKey>modern-acs</CommandKey></cwmp:Reboot>`), nil
	case "FactoryReset":
		return envelope(id, `<cwmp:FactoryReset/>`), nil
	case "Download":
		ft := p.FileType
		if ft == "" {
			ft = "1 Firmware Upgrade Image"
		}
		return envelope(id, `<cwmp:Download><CommandKey>modern-acs</CommandKey><FileType>`+
			xmlEscape(ft)+`</FileType><URL>`+xmlEscape(p.URL)+
			`</URL><Username/><Password/><FileSize>0</FileSize><TargetFileName/><DelaySeconds>0</DelaySeconds><SuccessURL/><FailureURL/></cwmp:Download>`), nil
	case "GetParameterValues":
		var b strings.Builder
		b.WriteString(`<cwmp:GetParameterValues><ParameterNames>`)
		for _, n := range p.Names {
			b.WriteString(`<string>` + xmlEscape(n) + `</string>`)
		}
		b.WriteString(`</ParameterNames></cwmp:GetParameterValues>`)
		return envelope(id, b.String()), nil
	case "SetParameterValues":
		keys := make([]string, 0, len(p.Params))
		for k := range p.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString(`<cwmp:SetParameterValues><ParameterList>`)
		for _, k := range keys {
			b.WriteString(`<ParameterValueStruct><Name>` + xmlEscape(k) +
				`</Name><Value>` + xmlEscape(p.Params[k]) + `</Value></ParameterValueStruct>`)
		}
		b.WriteString(`</ParameterList><ParameterKey>modern-acs</ParameterKey></cwmp:SetParameterValues>`)
		return envelope(id, b.String()), nil
	}
	return "", fmt.Errorf("unsupported rpc %q", rpc)
}

func getValuesResponse(id string, values map[string]string) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(`<cwmp:GetParameterValuesResponse><ParameterList>`)
	for _, k := range keys {
		b.WriteString(`<ParameterValueStruct><Name>` + xmlEscape(k) +
			`</Name><Value>` + xmlEscape(values[k]) + `</Value></ParameterValueStruct>`)
	}
	b.WriteString(`</ParameterList></cwmp:GetParameterValuesResponse>`)
	return envelope(id, b.String())
}

// applyProfile enqueues the device profile as SetParameterValues once,
// when the queue is empty, so settings reach the CPE on this session.
func applyProfile(device string) {
	if store == nil || store.db == nil || store.QueueLen(device) > 0 {
		return
	}
	prof, err := profileForDevice(store.db, device)
	if err != nil || prof == nil || len(prof.Settings) == 0 {
		return
	}
	payload, _ := json.Marshal(map[string]any{"params": prof.Settings})
	store.EnqueueWithPayload(device, "SetParameterValues", string(payload))
}

type rpcRequest struct {
	Device  string          `json:"device"`
	RPC     string          `json:"rpc"`
	Payload json.RawMessage `json:"payload"`
}

// rpcHandler queues Download/Reboot/Get/SetParameterValues for a device.
func rpcHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Device == "" {
		http.Error(w, "device and rpc required", http.StatusBadRequest)
		return
	}
	if _, err := buildRPCEnvelope(req.Device, req.RPC, string(req.Payload)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	store.EnqueueWithPayload(req.Device, req.RPC, string(req.Payload))
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"queued":"%s","device":"%s"}`, req.RPC, req.Device)
}

// backupCommand builds the pg_dump invocation for DATABASE_URL.
func backupCommand() *exec.Cmd {
	return exec.Command("pg_dump", "--no-owner", "--format=plain", os.Getenv("DATABASE_URL"))
}

func pgDumpBackup(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("DATABASE_URL") == "" {
		http.Error(w, "DATABASE_URL not set", http.StatusInternalServerError)
		return
	}
	out, err := backupCommand().Output()
	if err != nil {
		http.Error(w, "pg_dump failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/sql")
	w.Header().Set("Content-Disposition", "attachment; filename=modern-acs-backup.sql")
	_, _ = w.Write(out)
}

func pgRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if os.Getenv("DATABASE_URL") == "" {
		http.Error(w, "DATABASE_URL not set", http.StatusInternalServerError)
		return
	}
	cmd := exec.Command("psql", "--single-transaction", "-v", "ON_ERROR_STOP=1", os.Getenv("DATABASE_URL"))
	cmd.Stdin = r.Body
	out, err := cmd.CombinedOutput()
	if err != nil {
		http.Error(w, "psql restore failed: "+string(out), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"restored":true}`)
}

// tlsConfigFromEnv enables mutual TLS when TLS_CLIENT_CA points to a CA
// bundle: clients must present a certificate signed by that CA.
func tlsConfigFromEnv() (*tls.Config, error) {
	caPath := os.Getenv("TLS_CLIENT_CA")
	if caPath == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(caPath)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no certificates in %s", caPath)
	}
	return &tls.Config{
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs:  pool,
		MinVersion: tls.VersionTLS12,
	}, nil
}
