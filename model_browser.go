package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxModelPage = 100
const maxModelValue = 2048

type modelBrowseQuery struct {
	Device      string
	Prefix      string
	Search      string
	Limit       int
	Offset      int
	GroupOffset int
}
type modelGroup struct {
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
	Count  int64  `json:"count"`
}
type modelField struct {
	Path      string  `json:"path"`
	Value     *string `json:"value"`
	Redacted  bool    `json:"redacted"`
	Truncated bool    `json:"truncated"`
}
type modelBrowseResponse struct {
	Device      string       `json:"device"`
	Prefix      string       `json:"prefix"`
	Search      string       `json:"search"`
	Limit       int          `json:"limit"`
	Offset      int          `json:"offset"`
	GroupOffset int          `json:"group_offset"`
	GroupTotal  int64        `json:"group_total"`
	FieldTotal  int64        `json:"field_total"`
	Groups      []modelGroup `json:"groups"`
	Fields      []modelField `json:"fields"`
}

func safeModelText(s string, max int) bool {
	if len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func parseModelBrowse(q url.Values) (modelBrowseQuery, error) {
	out := modelBrowseQuery{Device: q.Get("device"), Prefix: q.Get("prefix"), Search: strings.TrimSpace(q.Get("q")), Limit: 50}
	if strings.TrimSpace(out.Device) == "" || !safeModelText(out.Device, 256) || !safeModelText(out.Prefix, 1024) || !safeModelText(out.Search, 256) {
		return out, errors.New("invalid model-browser input")
	}
	if out.Prefix != "" && (!strings.HasSuffix(out.Prefix, ".") || strings.HasPrefix(out.Prefix, ".") || strings.Contains(out.Prefix, "..")) {
		return out, errors.New("prefix must be a complete dotted object path")
	}
	for key, target := range map[string]*int{"limit": &out.Limit, "offset": &out.Offset, "group_offset": &out.GroupOffset} {
		if s := q.Get(key); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 || n > 1000000 {
				return out, errors.New("invalid pagination")
			}
			*target = n
		}
	}
	if out.Limit < 1 || out.Limit > maxModelPage {
		return out, errors.New("limit must be 1..100")
	}
	return out, nil
}

func browserSensitive(path string, value sql.NullString) bool {
	p := strings.ToLower(path)
	last := p[strings.LastIndex(p, ".")+1:]
	if value.Valid {
		if strings.HasPrefix(value.String, "enc:v1:") {
			return true
		}
		if strings.Contains(value.String, "://") {
			if u, err := url.Parse(value.String); err == nil && u.User != nil {
				return true // URL-embedded credentials
			}
		}
	}
	return isSensitive(path) || strings.Contains(p, "token") || strings.Contains(p, "credential") || strings.Contains(p, "authorization") || strings.Contains(p, "passphrase") ||
		last == "pin" || last == "pincode" || last == "wpspin"
}
func browserField(path string, value sql.NullString, truncated bool) modelField {
	f := modelField{Path: path}
	if browserSensitive(path, value) {
		f.Redacted = true
		return f
	}
	if value.Valid {
		v := value.String
		f.Value = &v
		f.Truncated = truncated
	}
	return f
}

// browseModel reads only one device. The prefix comparison is literal rather
// than LIKE, so wildcard characters in user input cannot change the scope.
func browseModel(ctx context.Context, db *sql.DB, q modelBrowseQuery) (modelBrowseResponse, error) {
	r := modelBrowseResponse{Device: q.Device, Prefix: q.Prefix, Search: q.Search, Limit: q.Limit, Offset: q.Offset, GroupOffset: q.GroupOffset, Groups: []modelGroup{}, Fields: []modelField{}}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT to_regclass('model_values') IS NOT NULL`).Scan(&exists); err != nil {
		return r, err
	}
	if !exists {
		return r, tx.Commit()
	}
	const matching = ` FROM model_values WHERE device=$1 AND left(param,char_length($2::text))=$2 AND ($3='' OR strpos(lower(param),lower($3))>0)`
	const rest = `substring(param FROM char_length($2::text)+1)`
	const grouped = ` AND strpos(` + rest + `,'.')>0 AND split_part(` + rest + `,'.',1)<>''`
	const direct = ` AND ($3<>'' OR strpos(` + rest + `,'.')=0)`
	const groupName = `split_part(` + rest + `,'.',1)`
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT `+groupName+`)`+matching+grouped, q.Device, q.Prefix, q.Search).Scan(&r.GroupTotal); err != nil {
		return r, err
	}
	groups, err := tx.QueryContext(ctx, `SELECT name,n FROM (SELECT `+groupName+` AS name,COUNT(*) AS n`+matching+grouped+` GROUP BY 1) g ORDER BY CASE WHEN name ~ '^[0-9]+$' THEN 0 ELSE 1 END, CASE WHEN name ~ '^[0-9]+$' THEN char_length(name) ELSE 0 END,name LIMIT $4 OFFSET $5`, q.Device, q.Prefix, q.Search, q.Limit, q.GroupOffset)
	if err != nil {
		return r, err
	}
	for groups.Next() {
		var g modelGroup
		if err = groups.Scan(&g.Name, &g.Count); err != nil {
			groups.Close()
			return r, err
		}
		g.Prefix = q.Prefix + g.Name + "."
		r.Groups = append(r.Groups, g)
	}
	err = groups.Err()
	groups.Close()
	if err != nil {
		return r, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+matching+direct, q.Device, q.Prefix, q.Search).Scan(&r.FieldTotal); err != nil {
		return r, err
	}
	fields, err := tx.QueryContext(ctx, `SELECT param,left(value,$6),COALESCE(char_length(value)>$6,false)`+matching+direct+` ORDER BY param LIMIT $4 OFFSET $5`, q.Device, q.Prefix, q.Search, q.Limit, q.Offset, maxModelValue)
	if err != nil {
		return r, err
	}
	for fields.Next() {
		var path string
		var value sql.NullString
		var truncated bool
		if err = fields.Scan(&path, &value, &truncated); err != nil {
			fields.Close()
			return r, err
		}
		r.Fields = append(r.Fields, browserField(path, value, truncated))
	}
	err = fields.Err()
	fields.Close()
	if err != nil {
		return r, err
	}
	return r, tx.Commit()
}

func deviceModelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	q, err := parseModelBrowse(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := browseModel(ctx, store.db, q)
	if err != nil {
		http.Error(w, "model data unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(result)
}
