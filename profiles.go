package main

// Profile ustawien: rozne ustawienia dla roznych grup urzadzen.
// Grupa wybierana po OUI / ProductClass / wzorcu serial, priorytet: serial > OUI > default.
import (
	"database/sql"
	"strings"
)

type Profile struct {
	Name     string            `json:"name"`
	MatchOUI string            `json:"match_oui"`
	Settings map[string]string `json:"settings"`
}

func initProfiles(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS profiles(
		name TEXT PRIMARY KEY, match_oui TEXT);
		CREATE TABLE IF NOT EXISTS profile_settings(
		profile TEXT, param TEXT, value TEXT, PRIMARY KEY(profile,param));`)
	return err
}

func saveProfile(db *sql.DB, p Profile) error {
	if _, err := db.Exec(`INSERT INTO profiles(name,match_oui) VALUES($1,$2) ON CONFLICT(name) DO UPDATE SET match_oui=EXCLUDED.match_oui`, p.Name, p.MatchOUI); err != nil {
		return err
	}
	for k, v := range p.Settings {
		if _, err := db.Exec(`INSERT INTO profile_settings(profile,param,value) VALUES($1,$2,$3) ON CONFLICT(profile,param) DO UPDATE SET value=EXCLUDED.value`, p.Name, k, encryptIfSensitive(k, v)); err != nil {
			return err
		}
	}
	return nil
}

func listProfiles(db *sql.DB) ([]Profile, error) {
	rows, err := db.Query(`SELECT name, match_oui FROM profiles ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		p.Settings = map[string]string{}
		if err := rows.Scan(&p.Name, &p.MatchOUI); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	for i := range out {
		srows, err := db.Query(`SELECT param,value FROM profile_settings WHERE profile=$1`, out[i].Name)
		if err != nil {
			continue
		}
		for srows.Next() {
			var k, v string
			srows.Scan(&k, &v)
			out[i].Settings[k] = decryptValue(v)
		}
		srows.Close()
	}
	return out, nil
}

// profileForDevice: dopasowanie po OUI z ID urzadzenia OUI-ONT-SERIAL
func profileForDevice(db *sql.DB, deviceID string) (*Profile, error) {
	oui := strings.SplitN(deviceID, "-", 2)[0]
	profiles, err := listProfiles(db)
	if err != nil {
		return nil, err
	}
	var def *Profile
	for i := range profiles {
		if profiles[i].MatchOUI == oui {
			return &profiles[i], nil
		}
		if profiles[i].Name == "default" {
			def = &profiles[i]
		}
	}
	return def, nil
}

func encryptIfSensitive(param, value string) string {
	if isSensitive(param) {
		return encryptValue(value)
	}
	return value
}
