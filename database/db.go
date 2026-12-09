package database

import (
	"database/sql"
	"fmt"
	"strings"

	_ "modernc.org/sqlite"
)

type DB struct {
	conn *sql.DB
	cm   *CipherManager
}

func InitDB(dbPath string) (*DB, error) {
	// WAL lets the background sync read while the UI writes; busy_timeout keeps
	// those two from surfacing as "database is locked" to the user.
	dsn := dbPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	if err := conn.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	cm, err := newCipherManager(dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize cipher manager: %w", err)
	}

	db := &DB{conn: conn, cm: cm}
	if err := db.migrate(); err != nil {
		return nil, err
	}

	return db, nil
}

func (db *DB) migrate() error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS session_info (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			did TEXT NOT NULL,
			handle TEXT NOT NULL,
			access_jwt TEXT NOT NULL,
			refresh_jwt TEXT NOT NULL,
			pds_host TEXT NOT NULL DEFAULT '',
			auth_type TEXT NOT NULL DEFAULT 'password',
			oauth_session_id TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS cache (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS saved_accounts (
			did TEXT PRIMARY KEY,
			handle TEXT NOT NULL,
			access_jwt TEXT NOT NULL,
			refresh_jwt TEXT NOT NULL,
			pds_host TEXT NOT NULL DEFAULT '',
			is_active INTEGER NOT NULL DEFAULT 0,
			auth_type TEXT NOT NULL DEFAULT 'password',
			oauth_session_id TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS oauth_sessions (
			did TEXT NOT NULL,
			session_id TEXT NOT NULL,
			data TEXT NOT NULL,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (did, session_id)
		);`,
		`CREATE TABLE IF NOT EXISTS oauth_auth_requests (
			state TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`,
	}

	for _, query := range queries {
		if _, err := db.conn.Exec(query); err != nil {
			return fmt.Errorf("failed to execute migration: %w", err)
		}
	}

	_, _ = db.conn.Exec(`ALTER TABLE session_info ADD COLUMN pds_host TEXT NOT NULL DEFAULT ''`)
	_, _ = db.conn.Exec(`ALTER TABLE session_info ADD COLUMN auth_type TEXT NOT NULL DEFAULT 'password'`)
	_, _ = db.conn.Exec(`ALTER TABLE session_info ADD COLUMN oauth_session_id TEXT NOT NULL DEFAULT ''`)
	_, _ = db.conn.Exec(`ALTER TABLE saved_accounts ADD COLUMN auth_type TEXT NOT NULL DEFAULT 'password'`)
	_, _ = db.conn.Exec(`ALTER TABLE saved_accounts ADD COLUMN oauth_session_id TEXT NOT NULL DEFAULT ''`)

	return nil
}

func (db *DB) SaveSession(did, handle, accessJwt, refreshJwt, pdsHost string) error {
	return db.saveAccountSession(did, handle, accessJwt, refreshJwt, pdsHost, "password", "")
}

func (db *DB) SaveOAuthAccountSession(did, handle, pdsHost, sessionID string) error {
	return db.saveAccountSession(did, handle, "", "", pdsHost, "oauth", sessionID)
}

func (db *DB) saveAccountSession(did, handle, accessJwt, refreshJwt, pdsHost, authType, oauthSessionID string) error {
	if authType == "" {
		authType = "password"
	}
	encAccess, err := db.cm.Encrypt(accessJwt)
	if err != nil {
		return fmt.Errorf("failed to encrypt access token: %w", err)
	}
	encRefresh, err := db.cm.Encrypt(refreshJwt)
	if err != nil {
		return fmt.Errorf("failed to encrypt refresh token: %w", err)
	}

	query := `
		INSERT INTO session_info (id, did, handle, access_jwt, refresh_jwt, pds_host, auth_type, oauth_session_id)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			did=excluded.did,
			handle=excluded.handle,
			access_jwt=excluded.access_jwt,
			refresh_jwt=excluded.refresh_jwt,
			pds_host=excluded.pds_host,
			auth_type=excluded.auth_type,
			oauth_session_id=excluded.oauth_session_id;
	`
	tx, err := db.conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err = tx.Exec(query, did, handle, encAccess, encRefresh, pdsHost, authType, oauthSessionID); err != nil {
		return err
	}

	if _, err = tx.Exec(`UPDATE saved_accounts SET is_active = 0 WHERE did != ?`, did); err != nil {
		return err
	}
	accQuery := `
		INSERT INTO saved_accounts (did, handle, access_jwt, refresh_jwt, pds_host, is_active, auth_type, oauth_session_id)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT(did) DO UPDATE SET
			handle=excluded.handle,
			access_jwt=excluded.access_jwt,
			refresh_jwt=excluded.refresh_jwt,
			pds_host=excluded.pds_host,
			is_active=1,
			auth_type=excluded.auth_type,
			oauth_session_id=excluded.oauth_session_id;
	`
	if _, err = tx.Exec(accQuery, did, handle, encAccess, encRefresh, pdsHost, authType, oauthSessionID); err != nil {
		return err
	}
	return tx.Commit()
}

type Session struct {
	DID            string
	Handle         string
	AccessJwt      string
	RefreshJwt     string
	PDSHost        string
	IsActive       bool
	AuthType       string
	OAuthSessionID string
}

func (db *DB) GetSession() (Session, error) {
	query := `SELECT did, handle, access_jwt, refresh_jwt, pds_host, auth_type, oauth_session_id FROM session_info WHERE id = 1`
	var s Session
	var rawAccess, rawRefresh string
	err := db.conn.QueryRow(query).Scan(&s.DID, &s.Handle, &rawAccess, &rawRefresh, &s.PDSHost, &s.AuthType, &s.OAuthSessionID)
	if err == sql.ErrNoRows {
		return Session{}, nil
	}
	if err != nil {
		return Session{}, err
	}
	if s.AuthType == "" {
		s.AuthType = "password"
	}

	s.AccessJwt, err = db.cm.Decrypt(rawAccess)
	if err != nil {
		return Session{}, fmt.Errorf("failed to decrypt access token: %w", err)
	}
	s.RefreshJwt, err = db.cm.Decrypt(rawRefresh)
	if err != nil {
		return Session{}, fmt.Errorf("failed to decrypt refresh token: %w", err)
	}

	if s.AuthType == "password" && (!strings.HasPrefix(rawAccess, encPrefix) || !strings.HasPrefix(rawRefresh, encPrefix)) {
		if saveErr := db.SaveSession(s.DID, s.Handle, s.AccessJwt, s.RefreshJwt, s.PDSHost); saveErr != nil {
			fmt.Printf("warning: failed to re-encrypt legacy session: %v\n", saveErr)
		}
	}

	return s, nil
}

func (db *DB) GetSavedAccounts() ([]Session, error) {
	activeSess, _ := db.GetSession()

	rows, err := db.conn.Query(`SELECT did, handle, access_jwt, refresh_jwt, pds_host, is_active, auth_type, oauth_session_id FROM saved_accounts ORDER BY is_active DESC, handle ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var accounts []Session
	foundActive := false
	for rows.Next() {
		var s Session
		var rawAccess, rawRefresh string
		var activeInt int
		if err := rows.Scan(&s.DID, &s.Handle, &rawAccess, &rawRefresh, &s.PDSHost, &activeInt, &s.AuthType, &s.OAuthSessionID); err != nil {
			continue
		}
		if s.AuthType == "" {
			s.AuthType = "password"
		}
		accJwt, err1 := db.cm.Decrypt(rawAccess)
		refJwt, err2 := db.cm.Decrypt(rawRefresh)
		if err1 != nil || err2 != nil {
			continue
		}
		s.AccessJwt = accJwt
		s.RefreshJwt = refJwt
		s.IsActive = activeInt == 1 || (activeSess.DID != "" && s.DID == activeSess.DID)
		if s.DID == activeSess.DID {
			foundActive = true
		}
		accounts = append(accounts, s)
	}

	if activeSess.DID != "" && !foundActive {
		activeSess.IsActive = true
		_ = db.saveAccountSession(activeSess.DID, activeSess.Handle, activeSess.AccessJwt, activeSess.RefreshJwt, activeSess.PDSHost, activeSess.AuthType, activeSess.OAuthSessionID)
		accounts = append([]Session{activeSess}, accounts...)
	}

	return accounts, nil
}

func (db *DB) SwitchAccount(did string) (Session, error) {
	var s Session
	var rawAccess, rawRefresh string
	var activeInt int
	err := db.conn.QueryRow(`SELECT did, handle, access_jwt, refresh_jwt, pds_host, is_active, auth_type, oauth_session_id FROM saved_accounts WHERE did = ?`, did).
		Scan(&s.DID, &s.Handle, &rawAccess, &rawRefresh, &s.PDSHost, &activeInt, &s.AuthType, &s.OAuthSessionID)
	if err != nil {
		return Session{}, err
	}
	if s.AuthType == "" {
		s.AuthType = "password"
	}
	s.AccessJwt, err = db.cm.Decrypt(rawAccess)
	if err != nil {
		return Session{}, err
	}
	s.RefreshJwt, err = db.cm.Decrypt(rawRefresh)
	if err != nil {
		return Session{}, err
	}
	if err := db.saveAccountSession(s.DID, s.Handle, s.AccessJwt, s.RefreshJwt, s.PDSHost, s.AuthType, s.OAuthSessionID); err != nil {
		return Session{}, err
	}
	s.IsActive = true
	return s, nil
}

func (db *DB) RemoveSavedAccount(did string) error {
	if _, err := db.conn.Exec(`DELETE FROM saved_accounts WHERE did = ?`, did); err != nil {
		return err
	}
	_, _ = db.conn.Exec(`DELETE FROM oauth_sessions WHERE did = ?`, did)
	activeSess, _ := db.GetSession()
	if activeSess.DID == did {
		accounts, _ := db.GetSavedAccounts()
		if len(accounts) > 0 {
			next := accounts[0]
			return db.saveAccountSession(next.DID, next.Handle, next.AccessJwt, next.RefreshJwt, next.PDSHost, next.AuthType, next.OAuthSessionID)
		}
		return db.ClearSession()
	}
	return nil
}

func (db *DB) SaveOAuthSessionData(did, sessionID, payload string) error {
	enc, err := db.cm.Encrypt(payload)
	if err != nil {
		return fmt.Errorf("failed to encrypt oauth session: %w", err)
	}
	_, err = db.conn.Exec(`
		INSERT INTO oauth_sessions (did, session_id, data, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(did, session_id) DO UPDATE SET
			data=excluded.data,
			updated_at=CURRENT_TIMESTAMP;
	`, did, sessionID, enc)
	return err
}

func (db *DB) GetOAuthSessionData(did, sessionID string) (string, error) {
	var raw string
	err := db.conn.QueryRow(`SELECT data FROM oauth_sessions WHERE did = ? AND session_id = ?`, did, sessionID).Scan(&raw)
	if err != nil {
		return "", err
	}
	dec, err := db.cm.Decrypt(raw)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt oauth session: %w", err)
	}
	return dec, nil
}

func (db *DB) DeleteOAuthSessionData(did, sessionID string) error {
	_, err := db.conn.Exec(`DELETE FROM oauth_sessions WHERE did = ? AND session_id = ?`, did, sessionID)
	return err
}

func (db *DB) SaveOAuthAuthRequest(state, payload string) error {
	enc, err := db.cm.Encrypt(payload)
	if err != nil {
		return fmt.Errorf("failed to encrypt oauth auth request: %w", err)
	}
	_, err = db.conn.Exec(`INSERT INTO oauth_auth_requests (state, data) VALUES (?, ?)`, state, enc)
	return err
}

func (db *DB) GetOAuthAuthRequest(state string) (string, error) {
	var raw string
	err := db.conn.QueryRow(`SELECT data FROM oauth_auth_requests WHERE state = ?`, state).Scan(&raw)
	if err != nil {
		return "", err
	}
	dec, err := db.cm.Decrypt(raw)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt oauth auth request: %w", err)
	}
	return dec, nil
}

func (db *DB) DeleteOAuthAuthRequest(state string) error {
	_, err := db.conn.Exec(`DELETE FROM oauth_auth_requests WHERE state = ?`, state)
	return err
}

func (db *DB) ClearSession() error {
	_, err := db.conn.Exec(`DELETE FROM session_info WHERE id = 1`)
	return err
}

func (db *DB) Close() error {
	return db.conn.Close()
}

