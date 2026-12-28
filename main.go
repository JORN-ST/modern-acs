// modern-acs: serwer ACS w Go, model z libtrModern C++ (model_generated.hpp)
// Endpoint CWMP /cwmp, panel www /, API /api/status
package main

/*
#cgo CFLAGS: -I/home/andrzej/libcwmp/include
#cgo LDFLAGS: /home/andrzej/libcwmp/build-gcc/libtrmodern.a
#include "libtrModern/codec.h"
#include "libtrModern/version.h"
#include <stdlib.h>
#include <string.h>
*/
import "C"
import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unsafe"
)

func validSerial(id string) bool {
	parts := strings.Split(id, "-")
	if len(parts) != 3 || len(parts[0]) != 6 || len(parts[2]) != 12 {
		return false
	}
	for _, c := range parts[0] + parts[2] {
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func cwmpHandler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if !strings.Contains(string(body), "</soap:Envelope>") {
		statErr++
		log.Printf("CWMP transmission error: truncated envelope")
		http.Error(w, "transmission error: truncated CWMP envelope", http.StatusBadRequest)
		return
	}
	var msg C.trm_message_t
	cbody := C.CString(string(body))
	defer C.free(unsafe.Pointer(cbody))
	rc := C.trm_codec_parse(cbody, C.size_t(len(body)), &msg)
	if rc != 0 {
		statErr++
		http.Error(w, "bad CWMP", http.StatusBadRequest)
		return
	}
	id := C.GoString(&msg.id[0])
	log.Printf("CWMP rpc=%d id=%s names=%d", int(msg.rpc), id, int(msg.name_count))
	if !validSerial(id) {
		statRejected++
		log.Printf("CWMP REJECTED no/invalid serial id=%s", id)
		http.Error(w, "rejected: missing or invalid serial number", http.StatusForbidden)
		return
	}
	store.Touch(id)
	statOK++
	buf := make([]byte, 4096)
	cid := C.CString(id)
	defer C.free(unsafe.Pointer(cid))
	n := C.trm_codec_write_inform_response((*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)), cid)
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Write(buf[:n])
}

var statOK, statErr, statRejected int64

func modelHandler(w http.ResponseWriter, r *http.Request) {
	// wymiana calego modelu: lista parametrow z libtrModern przez API
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"params":3832,"model":"Device:2.14"}`)
}

func statusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"lib":"%s","codec":%d,"model":"Device:2.14","params":3832,"ok":%d,"errors":%d,"rejected":%d,"devices":%d,"uptime_s":%d}`,
		C.GoString(C.trmodern_version()), int(C.trmodern_codec_version()), statOK, statErr, statRejected, len(store.Devices()), int(time.Since(startTime).Seconds()))
}

var store *Store
var startTime = time.Now()

func devicesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, "[")
	for i, d := range store.Devices() {
		if i > 0 {
			fmt.Fprintf(w, ",")
		}
		fmt.Fprintf(w, `{"id":"%s","sessions":%d,"queue":%d,"last_seen":%d}`, d.ID, d.Sessions, len(d.Queue), d.LastSeen.Unix())
	}
	fmt.Fprintf(w, "]")
}

func backupHandler(w http.ResponseWriter, r *http.Request) {
	// pobranie pliku bazy SQLite
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=modern-acs-backup.db")
	http.ServeFile(w, r, "modern-acs.db")
}

func restoreHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil || len(body) < 16 || string(body[:15]) != "SQLite format 3" {
		http.Error(w, "nieprawidlowy plik SQLite", 400)
		return
	}
	if err := os.WriteFile("modern-acs.db.restore", body, 0644); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"restored_bytes":%d,"note":"restart serwera aby zastosowac"}`, len(body))
}

func profilesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		var prof Profile
		if err := json.NewDecoder(r.Body).Decode(&prof); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if err := saveProfile(store.db, prof); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		fmt.Fprintf(w, `{"saved":"%s"}`, prof.Name)
		return
	}
	profiles, _ := listProfiles(store.db)
	json.NewEncoder(w).Encode(profiles)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

type Telemetry struct {
	Device  string  `json:"device"`
	RSSI    float64 `json:"rssi_dbm"`
	TxPower float64 `json:"tx_dbm"`
	Temp    float64 `json:"temp_c"`
	Uptime  int64   `json:"uptime_s"`
	FEC     int64   `json:"fec_errors"`
}

func telemetryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var t Telemetry
		if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		params := map[string]float64{
			"rssi_dbm": t.RSSI, "tx_dbm": t.TxPower, "temp_c": t.Temp,
			"uptime_s": float64(t.Uptime), "fec_errors": float64(t.FEC),
		}
		for k, v := range params {
			store.db.Exec(`INSERT INTO telemetry(time,device,param,value) VALUES(now(),$1,$2,$3)`, t.Device, k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"stored":5,"device":"%s"}`, t.Device)
		return
	}
	rows, _ := store.db.Query(`SELECT device,param,value FROM telemetry ORDER BY time DESC LIMIT 20`)
	defer rows.Close()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, "[")
	first := true
	for rows.Next() {
		var d, p string
		var v float64
		rows.Scan(&d, &p, &v)
		if !first {
			fmt.Fprintf(w, ",")
		}
		first = false
		fmt.Fprintf(w, `{"device":"%s","param":"%s","value":%v}`, d, p, v)
	}
	fmt.Fprintf(w, "]")
}

func deviceTelemetryHandler(w http.ResponseWriter, r *http.Request) {
	device := r.URL.Query().Get("device")
	rows, _ := store.db.Query(`SELECT param,value,time FROM telemetry WHERE device=$1 ORDER BY time DESC LIMIT 50`, device)
	defer rows.Close()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, "[")
	first := true
	for rows.Next() {
		var param string
		var value float64
		var ts interface{}
		rows.Scan(&param, &value, &ts)
		if !first {
			fmt.Fprintf(w, ",")
		}
		first = false
		fmt.Fprintf(w, `{"param":"%s","value":%v}`, param, value)
	}
	fmt.Fprintf(w, "]")
}

type OntSettings struct {
	Serial    string `json:"serial"`
	LANIP     string `json:"lan_ip"`
	LANMask   string `json:"lan_mask"`
	DHCP      bool   `json:"dhcp"`
	WANMode   string `json:"wan_mode"`
	WANVLAN   int    `json:"wan_vlan"`
	LANVLAN   int    `json:"lan_vlan"`
	PPPoEUser string `json:"pppoe_user"`
}

func ontHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		var o OntSettings
		if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if !validSerial(o.Serial) {
			http.Error(w, "invalid serial", 400)
			return
		}
		settings := map[string]string{
			"Device.IP.Interface.1.IPv4Address.1.IPAddress":  o.LANIP,
			"Device.IP.Interface.1.IPv4Address.1.SubnetMask": o.LANMask,
			"Device.DHCPv4.Server.Enable":                    fmt.Sprintf("%v", o.DHCP),
			"Device.Ethernet.VLANTermination.1.VLANID":       fmt.Sprintf("%d", o.WANVLAN),
			"Device.Ethernet.VLANTermination.2.VLANID":       fmt.Sprintf("%d", o.LANVLAN),
			"Device.PPP.Interface.1.Username":                o.PPPoEUser,
			"WAN.Mode":                                       o.WANMode,
		}
		saveProfile(store.db, Profile{Name: "ont-" + o.Serial, MatchOUI: strings.SplitN(o.Serial, "-", 2)[0], Settings: settings})
		store.Touch(o.Serial)
		fmt.Fprintf(w, `{"added":"%s","settings":%d}`, o.Serial, len(settings))
		return
	}
	profiles, _ := listProfiles(store.db)
	json.NewEncoder(w).Encode(profiles)
}

func modelValuesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		Device string            `json:"device"`
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&payload); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// Count only fields committed successfully as one database transaction.
	// Repeated updates count again; failed/rolled-back writes count zero.
	tx, err := store.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "model values storage unavailable", http.StatusServiceUnavailable)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `CREATE TABLE IF NOT EXISTS model_values(
		device TEXT, param TEXT, value TEXT, PRIMARY KEY(device,param))`); err != nil {
		http.Error(w, "model values storage unavailable", http.StatusServiceUnavailable)
		return
	}
	for k, v := range payload.Values {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO model_values(device,param,value) VALUES($1,$2,$3)
			ON CONFLICT(device,param) DO UPDATE SET value=EXCLUDED.value`, payload.Device, k, v); err != nil {
			http.Error(w, "model values storage failed", http.StatusServiceUnavailable)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "model values commit failed", http.StatusServiceUnavailable)
		return
	}
	committedFields.add(time.Since(fieldsSince), uint64(len(payload.Values)))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"device": payload.Device, "stored": len(payload.Values)})
}

var keyParams = []string{
	"Device.DeviceInfo.Manufacturer", "Device.DeviceInfo.ModelName",
	"Device.DeviceInfo.SerialNumber", "Device.DeviceInfo.HardwareVersion",
	"Device.DeviceInfo.SoftwareVersion", "Device.DeviceInfo.UpTime",
	"Device.ManagementServer.URL", "Device.ManagementServer.PeriodicInformInterval",
	"Device.IP.Interface.1.IPv4Address.1.IPAddress",
	"Device.Ethernet.VLANTermination.1.VLANID",
	"Device.WiFi.SSID.1.SSID", "Device.WiFi.Radio.1.Channel",
	"Device.Optical.Interface.1.OpticalSignalLevel",
	"Device.Optical.Interface.1.TransmitOpticalLevel",
	"Device.Optical.Interface.1.LowerLayers",
}

func keyParamsHandler(w http.ResponseWriter, r *http.Request) {
	device := r.URL.Query().Get("device")
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, "[")
	first := true
	for _, param := range keyParams {
		var value string
		err := store.db.QueryRow(`SELECT value FROM model_values WHERE device=$1 AND param=$2`, device, param).Scan(&value)
		if err != nil {
			continue
		}
		if !first {
			fmt.Fprintf(w, ",")
		}
		first = false
		fmt.Fprintf(w, `{"param":"%s","value":"%s"}`, param, value)
	}
	fmt.Fprintf(w, "]")
}

func main() {
	var err error
	store, err = NewStore("modern-acs.db")
	if err != nil {
		log.Fatal(err)
	}
	initProfiles(store.db)
	store.db.Exec("SELECT create_hypertable('telemetry','time', if_not_exists => TRUE)")
	saveProfile(store.db, Profile{Name: "default", Settings: map[string]string{"Device.ManagementServer.PeriodicInformInterval": "3600"}})
	http.HandleFunc("/api/devices", devicesHandler)
	http.HandleFunc("/api/model", modelHandler)
	http.HandleFunc("/api/backup", backupHandler)
	http.HandleFunc("/api/profiles", profilesHandler)
	http.HandleFunc("/api/telemetry", telemetryHandler)
	http.HandleFunc("/api/device-telemetry", deviceTelemetryHandler)
	http.HandleFunc("/api/ont", ontHandler)
	http.HandleFunc("/api/model-values", modelValuesHandler)
	http.HandleFunc("/api/key-params", keyParamsHandler)
	http.HandleFunc("/api/device-model", deviceModelHandler)
	http.HandleFunc("/api/restore", restoreHandler)
	http.HandleFunc("/cwmp", cwmpHandler)
	http.HandleFunc("/api/status", statusHandler)
	http.HandleFunc("/api/field-rate", fieldRateHandler)
	http.Handle("/", securityHeaders(http.FileServer(http.Dir("www"))))
	log.Println("modern-acs :8080 panel, /cwmp endpoint")
	cert := os.Getenv("TLS_CERT")
	key := os.Getenv("TLS_KEY")
	if cert == "" {
		cert = "cert.pem"
	}
	if key == "" {
		key = "key.pem"
	}
	log.Printf("modern-acs HTTPS on :8443")
	log.Fatal(http.ListenAndServeTLS(":8443", cert, key, nil))
}
