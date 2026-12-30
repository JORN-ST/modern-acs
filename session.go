package main

import (
	"database/sql"
	"log"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"os"
)

type Device struct {
	ID       string
	LastSeen time.Time
	Sessions int
	Queue    []string
}

type Store struct {
	mu      sync.Mutex
	devices map[string]*Device
	db      *sql.DB
}

func NewStore(path string) (*Store, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = path
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS devices(
		id TEXT PRIMARY KEY, last_seen BIGINT, sessions INTEGER);
		CREATE TABLE IF NOT EXISTS telemetry(
		time TIMESTAMPTZ NOT NULL, device TEXT, param TEXT, value DOUBLE PRECISION);
		CREATE TABLE IF NOT EXISTS rpc_queue(
		id BIGSERIAL PRIMARY KEY, device TEXT, rpc TEXT, created BIGINT, payload TEXT);
		ALTER TABLE rpc_queue ADD COLUMN IF NOT EXISTS payload TEXT;`)
	if err != nil {
		return nil, err
	}
	return &Store{devices: map[string]*Device{}, db: db}, nil
}

func (s *Store) Touch(id string) *Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[id]
	if !ok {
		d = &Device{ID: id}
		s.devices[id] = d
	}
	d.LastSeen = time.Now()
	d.Sessions++
	_, err := s.db.Exec(`INSERT INTO devices(id,last_seen,sessions) VALUES($1,$2,1) ON CONFLICT(id) DO UPDATE SET last_seen=EXCLUDED.last_seen, sessions=devices.sessions+1`,
		id, d.LastSeen.Unix())
	if err != nil {
		log.Printf("store touch: %v", err)
	}
	return d
}

func (s *Store) Enqueue(device, rpc string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.devices[device]; ok {
		d.Queue = append(d.Queue, rpc)
	}
	_, _ = s.db.Exec(`INSERT INTO rpc_queue(device,rpc,created) VALUES($1,$2,$3)`,
		device, rpc, time.Now().Unix())
}

func (s *Store) Devices() []*Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Device, 0, len(s.devices))
	for _, d := range s.devices {
		out = append(out, d)
	}
	return out
}

func (s *Store) EnqueueWithPayload(device, rpc, payload string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.devices[device]; ok {
		d.Queue = append(d.Queue, rpc)
	}
	_, _ = s.db.Exec(`INSERT INTO rpc_queue(device,rpc,created,payload) VALUES($1,$2,$3,$4)`,
		device, rpc, time.Now().Unix(), payload)
}

func (s *Store) QueueLen(device string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.devices[device]; ok {
		return len(d.Queue)
	}
	return 0
}

// NextQueued pops the oldest queued RPC for a device.
func (s *Store) NextQueued(device string) (rpc, payload string, ok bool) {
	var id int64
	err := s.db.QueryRow(`SELECT id,rpc,COALESCE(payload,'') FROM rpc_queue WHERE device=$1 ORDER BY id LIMIT 1`, device).Scan(&id, &rpc, &payload)
	if err != nil {
		return "", "", false
	}
	_, _ = s.db.Exec(`DELETE FROM rpc_queue WHERE id=$1`, id)
	s.mu.Lock()
	if d, exists := s.devices[device]; exists && len(d.Queue) > 0 {
		d.Queue = d.Queue[1:]
	}
	s.mu.Unlock()
	return rpc, payload, true
}

// SetModelValue / ModelValues back Get/SetParameterValues.
func (s *Store) SetModelValue(device, param, value string) {
	_, _ = s.db.Exec(`CREATE TABLE IF NOT EXISTS model_values(device TEXT,param TEXT,value TEXT,PRIMARY KEY(device,param))`)
	_, _ = s.db.Exec(`INSERT INTO model_values(device,param,value) VALUES($1,$2,$3) ON CONFLICT(device,param) DO UPDATE SET value=EXCLUDED.value`, device, param, value)
}

func (s *Store) ModelValues(device string, names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		var v string
		if err := s.db.QueryRow(`SELECT value FROM model_values WHERE device=$1 AND param=$2`, device, n).Scan(&v); err == nil {
			out[n] = v
		} else {
			out[n] = ""
		}
	}
	return out
}
