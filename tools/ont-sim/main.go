// Symulator ONT: rejestracja Inform, wymiana calego modelu,
// statusy i bledy per urzadzenie na stdout
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"math/rand"
)

func main() {
	n := flag.Int("n", 1000, "liczba ONT")
	conc := flag.Int("c", 100, "rownoczesnosc")
	base := flag.String("url", "http://127.0.0.1:8080", "ACS base URL")
	mixed := flag.Bool("mixed", false, "100 devices: ok/no-serial/transmission errors")
	flag.Parse()
	var ok, fail atomic.Int64
	sem := make(chan struct{}, *conc)
	var wg sync.WaitGroup
	start := time.Now()
	client := &http.Client{Timeout: 15 * time.Second}
	for i := 0; i < *n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			// Numer seryjny zgodny z TR-069 DeviceId: OUI (6 hex) + SerialNumber
			// Format ACS: ManufacturerOUI-ProductClass-SerialNumber, np. 001122-ONT-00000001AB
			mode := "ok"
			if *mixed {
				switch {
				case i%10 >= 7 && i%10 < 9:
					mode = "noserial"
				case i%10 == 9:
					mode = "txerror"
				}
			}
			oui := fmt.Sprintf("%06X", rand.Intn(0xFFFFFF))
			serial := fmt.Sprintf("%012X", rand.Int63n(0xFFFFFFFFFFFF))
			id := fmt.Sprintf("%s-ONT-%s", oui, serial)
			if mode == "noserial" {
				id = "ONT-NOSERIAL"
				serial = ""
			}
			body := fmt.Sprintf(`<soap:Envelope><soap:Header><cwmp:ID>%s</cwmp:ID></soap:Header><soap:Body><cwmp:Inform><DeviceId><Manufacturer>libtrModern</Manufacturer><OUI>%s</OUI><ProductClass>ONT</ProductClass><SerialNumber>%s</SerialNumber></DeviceId></cwmp:Inform></soap:Body></soap:Envelope>`, id, oui, serial)
			if mode == "txerror" {
				body = body[:len(body)/2]
			}
			resp, err := client.Post(*base+"/cwmp", "text/xml", strings.NewReader(body))
			if err != nil {
				fail.Add(1)
				fmt.Printf("%s REJESTRACJA BLAD %v\n", id, err)
				return
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 || !strings.Contains(string(b), "InformResponse") {
				fail.Add(1)
				fmt.Printf("%s REJESTRACJA BLAD HTTP %d\n", id, resp.StatusCode)
				return
			}
			// wymiana calego modelu danych
			mr, err := client.Get(*base + "/api/model")
			if err != nil {
				fail.Add(1)
				fmt.Printf("%s MODEL BLAD %v\n", id, err)
				return
			}
			mb, _ := io.ReadAll(mr.Body)
			mr.Body.Close()
			if mr.StatusCode != 200 || !strings.Contains(string(mb), `"params":3832`) {
				fail.Add(1)
				fmt.Printf("%s MODEL BLAD HTTP %d %s\n", id, mr.StatusCode, mb)
				return
			}
			// telemetria: laser RSSI/Tx, temperatura, uptime, FEC
			tel := fmt.Sprintf(`{"device":"%s","rssi_dbm":%.1f,"tx_dbm":%.1f,"temp_c":%.1f,"uptime_s":%d,"fec_errors":%d}`,
				id, -18-rand.Float64()*10, 1+rand.Float64()*3, 35+rand.Float64()*25,
				rand.Int63n(30*86400), rand.Int63n(10000))
			tr, err := client.Post(*base+"/api/telemetry", "application/json", strings.NewReader(tel))
			if err != nil || tr.StatusCode != 200 {
				fail.Add(1)
				fmt.Printf("%s TELEMETRIA BLAD\n", id)
				return
			}
			tr.Body.Close()
			ok.Add(1)
			if i%100 == 0 {
				fmt.Printf("%s OK zarejestrowany, model 3832 parametry\n", id)
			}
		}(i)
	}
	wg.Wait()
	el := time.Since(start)
	fmt.Printf("ONT=%d conc=%d ok=%d fail=%d czas=%v %.0f urzadzen/s\n",
		*n, *conc, ok.Load(), fail.Load(), el, float64(*n)/el.Seconds())
}
