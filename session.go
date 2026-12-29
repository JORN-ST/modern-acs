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
		id BIGSERIAL PRIMARY KEY, device TEXT, rpc TEXT, created BIGINT);
 CREATE TABLE IF NOT EXISTS model_values(device TEXT,param TEXT,value TEXT,value_type TEXT,PRIMARY KEY(device,param));
 ALTER TABLE model_values ADD COLUMN IF NOT EXISTS value_type TEXT;
 CREATE TABLE IF NOT EXISTS cwmp_completed(session_hash TEXT PRIMARY KEY,device TEXT NOT NULL,field_count INTEGER NOT NULL,completed_at TIMESTAMPTZ NOT NULL DEFAULT now());`)
	if err != nil {
		db.Close()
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
	copy := *d
	copy.Queue = append([]string(nil), d.Queue...)
	return &copy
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
		copy := *d
		copy.Queue = append([]string(nil), d.Queue...)
		out = append(out, &copy)
	}
	return out
}
