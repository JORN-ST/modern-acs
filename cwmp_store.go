package main

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CommitCWMP persists exactly once using the hash of the server-issued session
// token as a transaction marker; an ambiguous commit can be retried safely.
// Store values are not visible before the final empty POST commits this transaction.
func (s *Store) CommitCWMP(ctx context.Context, i cwmpInform, sessionHash string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var marker string
	e = tx.QueryRowContext(ctx, `INSERT INTO cwmp_completed(session_hash,device,field_count)
 VALUES($1,$2,$3) ON CONFLICT(session_hash) DO NOTHING RETURNING session_hash`, sessionHash, i.Device, len(i.Values)).Scan(&marker)
	duplicate := errors.Is(e, sql.ErrNoRows)
	if e != nil && !duplicate {
		return e
	}
	var sessions int
	var seen int64
	if duplicate {
		var device string
		var count int
		if e = tx.QueryRowContext(ctx, `SELECT device,field_count FROM cwmp_completed WHERE session_hash=$1`, sessionHash).Scan(&device, &count); e != nil {
			return e
		}
		if device != i.Device || count != len(i.Values) {
			return errors.New("session marker mismatch")
		}
		if e = tx.QueryRowContext(ctx, `SELECT last_seen,sessions FROM devices WHERE id=$1`, i.Device).Scan(&seen, &sessions); e != nil {
			return e
		}
	} else {
		// Existing rpc_queue has bare names only: never pretend pending commands executed.
		var pending bool
		if e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rpc_queue WHERE device=$1)`, i.Device).Scan(&pending); e != nil {
			return e
		}
		if pending {
			return errPendingRPC
		}
		seen = time.Now().Unix()
		if e = tx.QueryRowContext(ctx, `INSERT INTO devices(id,last_seen,sessions) VALUES($1,$2,1)
  ON CONFLICT(id) DO UPDATE SET last_seen=GREATEST(devices.last_seen,EXCLUDED.last_seen),sessions=devices.sessions+1
  RETURNING last_seen,sessions`, i.Device, seen).Scan(&seen, &sessions); e != nil {
			return e
		}
		for _, param := range i.Values {
			if _, e = tx.ExecContext(ctx, `INSERT INTO model_values(device,param,value,value_type) VALUES($1,$2,$3,$4)
   ON CONFLICT(device,param) DO UPDATE SET value=EXCLUDED.value,value_type=EXCLUDED.value_type`, i.Device, param.Name, param.Value, param.Type); e != nil {
				return e
			}
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	// Publish inventory only after commit; don't hold the global lock during SQL.
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.devices[i.Device]
	if d == nil {
		d = &Device{ID: i.Device}
		s.devices[i.Device] = d
	}
	if d.Sessions < sessions {
		d.Sessions = sessions
	}
	last := time.Unix(seen, 0)
	if d.LastSeen.Before(last) {
		d.LastSeen = last
	}
	return nil
}
