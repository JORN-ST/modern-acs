package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Isolated fake SQL driver provides actual database/sql transaction control,
// without touching the live TimescaleDB.
type fieldTestState struct {
	failWrite  bool
	failCommit bool
	commits    int
	rollbacks  int
	writes     int
}
type fieldTestConnector struct{ state *fieldTestState }

func (c fieldTestConnector) Connect(context.Context) (driver.Conn, error) {
	return &fieldTestConn{state: c.state}, nil
}
func (c fieldTestConnector) Driver() driver.Driver { return fieldTestDriver{state: c.state} }

type fieldTestDriver struct{ state *fieldTestState }

func (d fieldTestDriver) Open(string) (driver.Conn, error) {
	return &fieldTestConn{state: d.state}, nil
}

type fieldTestConn struct{ state *fieldTestState }

func (c *fieldTestConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (c *fieldTestConn) Close() error              { return nil }
func (c *fieldTestConn) Begin() (driver.Tx, error) { return &fieldTestTx{state: c.state}, nil }
func (c *fieldTestConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	if strings.Contains(q, "INSERT INTO model_values") {
		if c.state.failWrite {
			return nil, errors.New("injected insert failure")
		}
		c.state.writes++
	}
	return driver.RowsAffected(1), nil
}

type fieldTestTx struct{ state *fieldTestState }

func (tx *fieldTestTx) Commit() error {
	if tx.state.failCommit {
		return errors.New("injected commit failure")
	}
	tx.state.commits++
	return nil
}
func (tx *fieldTestTx) Rollback() error { tx.state.rollbacks++; return nil }

func TestModelFieldCommitAccounting(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		failWrite, failCommit bool
		wantStatus            int
		wantTotal             uint64
	}{
		{"success", false, false, 200, 2}, {"write failure", true, false, 503, 0}, {"commit failure", false, true, 503, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := store
			state := &fieldTestState{failWrite: tc.failWrite, failCommit: tc.failCommit}
			db := sql.OpenDB(fieldTestConnector{state: state})
			defer db.Close()
			store = &Store{db: db}
			committedFields = fieldCounter{}
			defer func() { store = previous; committedFields = fieldCounter{} }()
			req := httptest.NewRequest(http.MethodPost, "/api/model-values", strings.NewReader(`{"device":"demo","values":{"Device.X":"one","Device.Y":"two"}}`))
			rec := httptest.NewRecorder()
			modelValuesHandler(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("code=%d want %d", rec.Code, tc.wantStatus)
			}
			if got := committedFields.rates(time.Since(fieldsSince)).Total; got != tc.wantTotal {
				t.Fatalf("count=%d want %d", got, tc.wantTotal)
			}
			if tc.wantStatus == 200 && (state.commits != 1 || state.writes != 2) {
				t.Fatalf("success state=%+v", state)
			}
			if tc.failWrite && state.rollbacks != 1 {
				t.Fatalf("expected rollback: %+v", state)
			}
		})
	}
}
