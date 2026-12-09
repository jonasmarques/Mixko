package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"mixko/database"

	"github.com/bluesky-social/indigo/api/atproto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"github.com/bluesky-social/indigo/xrpc"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

var defaultOAuthScopes = []string{
	"atproto",
	"include:app.bsky.authFullApp",
	"include:chat.bsky.authFullChatClient",
}

var fallbackOAuthScopes = []string{
	"atproto",
	"transition:generic",
	"transition:chat.bsky",
}

var openBrowserURL = func(ctx context.Context, targetURL string) {
	if ctx != nil {
		runtime.BrowserOpenURL(ctx, targetURL)
	}
}

type persistedOAuthSession struct {
	Session     oauth.ClientSessionData `json:"session"`
	ClientID    string                  `json:"client_id"`
	CallbackURL string                  `json:"callback_url"`
}

type sqliteOAuthStore struct {
	db          *database.DB
	persist     bool
	clientID    string
	callbackURL string

	mu       sync.RWMutex
	sessions map[string]persistedOAuthSession
	requests map[string]oauth.AuthRequestData
}

func newSQLiteOAuthStore(db *database.DB, persist bool, clientID, callbackURL string) *sqliteOAuthStore {
	return &sqliteOAuthStore{
		db:          db,
		persist:     persist,
		clientID:    clientID,
		callbackURL: callbackURL,
		sessions:    make(map[string]persistedOAuthSession),
		requests:    make(map[string]oauth.AuthRequestData),
	}
}

func oauthSessionCacheKey(did syntax.DID, sessionID string) string {
	return did.String() + "|" + sessionID
}

func (s *sqliteOAuthStore) loadPersistedSession(did syntax.DID, sessionID string) (*persistedOAuthSession, error) {
	key := oauthSessionCacheKey(did, sessionID)
	s.mu.RLock()
	if cached, ok := s.sessions[key]; ok {
		s.mu.RUnlock()
		return &cached, nil
	}
	s.mu.RUnlock()

	if s.db == nil {
		return nil, fmt.Errorf("oauth session not found")
	}

	raw, err := s.db.GetOAuthSessionData(did.String(), sessionID)
	if err != nil {
		return nil, err
	}

	var persisted persistedOAuthSession
	if err := json.Unmarshal([]byte(raw), &persisted); err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.sessions[key] = persisted
	s.mu.Unlock()
	return &persisted, nil
}

func (s *sqliteOAuthStore) GetSession(ctx context.Context, did syntax.DID, sessionID string) (*oauth.ClientSessionData, error) {
	persisted, err := s.loadPersistedSession(did, sessionID)
	if err != nil {
		return nil, err
	}
	cp := persisted.Session
	return &cp, nil
}

func (s *sqliteOAuthStore) SaveSession(ctx context.Context, sess oauth.ClientSessionData) error {
	key := oauthSessionCacheKey(sess.AccountDID, sess.SessionID)
	persisted := persistedOAuthSession{
		Session:     sess,
		ClientID:    s.clientID,
		CallbackURL: s.callbackURL,
	}

	s.mu.Lock()
	if existing, ok := s.sessions[key]; ok {
		if persisted.ClientID == "" {
			persisted.ClientID = existing.ClientID
		}
		if persisted.CallbackURL == "" {
			persisted.CallbackURL = existing.CallbackURL
		}
	}
	s.sessions[key] = persisted
	s.mu.Unlock()

	if !s.persist || s.db == nil {
		return nil
	}

	raw, err := json.Marshal(persisted)
	if err != nil {
		return err
	}
	return s.db.SaveOAuthSessionData(sess.AccountDID.String(), sess.SessionID, string(raw))
}

func (s *sqliteOAuthStore) DeleteSession(ctx context.Context, did syntax.DID, sessionID string) error {
	key := oauthSessionCacheKey(did, sessionID)
	s.mu.Lock()
	delete(s.sessions, key)
	s.mu.Unlock()

	if s.db == nil {
		return nil
	}
	return s.db.DeleteOAuthSessionData(did.String(), sessionID)
}

func (s *sqliteOAuthStore) GetAuthRequestInfo(ctx context.Context, state string) (*oauth.AuthRequestData, error) {
	s.mu.RLock()
	if info, ok := s.requests[state]; ok {
		s.mu.RUnlock()
		return &info, nil
	}
	s.mu.RUnlock()

	if s.db == nil {
		return nil, fmt.Errorf("oauth auth request not found")
	}

	raw, err := s.db.GetOAuthAuthRequest(state)
	if err != nil {
		return nil, err
	}
	var info oauth.AuthRequestData
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (s *sqliteOAuthStore) SaveAuthRequestInfo(ctx context.Context, info oauth.AuthRequestData) error {
	s.mu.Lock()
	s.requests[info.State] = info
	s.mu.Unlock()

	if s.db == nil {
		return nil
	}
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return s.db.SaveOAuthAuthRequest(info.State, string(raw))
}

func (s *sqliteOAuthStore) DeleteAuthRequestInfo(ctx context.Context, state string) error {
	s.mu.Lock()
	delete(s.requests, state)
	s.mu.Unlock()

	if s.db == nil {
		return nil
	}
	return s.db.DeleteOAuthAuthRequest(state)
}

type oauthRoundTripper struct {
	session *oauth.ClientSession
	base    *http.Client
}

func newOAuthRoundTripper(sess *oauth.ClientSession, base *http.Client) *oauthRoundTripper {
	if base == nil {
		base = sharedHTTPClient
	}
	return &oauthRoundTripper{
		session: sess,
		base:    base,
	}
}

func (rt *oauthRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if rt.session == nil || rt.session.Data == nil {
		return nil, fmt.Errorf("oauth session is not initialized")
	}

	cloned := req.Clone(req.Context())
	if cloned.Body != nil && cloned.GetBody == nil {
		bodyBytes, err := io.ReadAll(cloned.Body)
		_ = cloned.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to buffer request body for oauth retry: %w", err)
		}
		cloned.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		cloned.ContentLength = int64(len(bodyBytes))
		cloned.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(bodyBytes)), nil
		}
	}

	chatParsed, chatErr := url.Parse(chatServiceHost)
	pdsParsed, pdsErr := url.Parse(rt.session.Data.HostURL)
	if chatErr == nil && pdsErr == nil && chatParsed.Host != "" && pdsParsed.Host != "" {
		if strings.EqualFold(cloned.URL.Host, chatParsed.Host) {
			cloned.URL.Scheme = pdsParsed.Scheme
			cloned.URL.Host = pdsParsed.Host
			cloned.Host = pdsParsed.Host
			if cloned.Header.Get("atproto-proxy") == "" {
				cloned.Header.Set("atproto-proxy", "did:web:api.bsky.chat#bsky_chat")
			}
		}
	}

	var nsid syntax.NSID
	if strings.HasPrefix(cloned.URL.Path, "/xrpc/") {
		candidate := strings.TrimPrefix(cloned.URL.Path, "/xrpc/")
		if slash := strings.IndexByte(candidate, '/'); slash >= 0 {
			candidate = candidate[:slash]
		}
		if parsed, err := syntax.ParseNSID(candidate); err == nil {
			nsid = parsed
		}
	}

	return rt.session.DoWithAuth(rt.base, cloned, nsid)
}

func buildOAuthXRPCClient(sess *oauth.ClientSession, did, handle string) *xrpc.Client {
	return &xrpc.Client{
		Client: &http.Client{
			Transport: newOAuthRoundTripper(sess, sharedHTTPClient),
		},
		Host: sess.Data.HostURL,
		Auth: &xrpc.AuthInfo{
			Did:    did,
			Handle: handle,
		},
	}
}

func (s *AuthService) resumeOAuthSession(ctx context.Context, didStr, handle, sessionID string) (string, error) {
	did, err := syntax.ParseDID(didStr)
	if err != nil {
		return "", fmt.Errorf("invalid oauth DID: %w", err)
	}
	store := newSQLiteOAuthStore(s.clientMgr.db, true, "", "")
	persisted, err := store.loadPersistedSession(did, sessionID)
	if err != nil {
		return "", fmt.Errorf("failed to load persisted oauth session: %w", err)
	}

	cfg := oauth.NewLocalhostConfig(persisted.CallbackURL, persisted.Session.Scopes)
	if persisted.ClientID != "" {
		cfg.ClientID = persisted.ClientID
	}
	cfg.UserAgent = "Mixko-Desktop"
	store.clientID = cfg.ClientID
	store.callbackURL = cfg.CallbackURL

	app := oauth.NewClientApp(&cfg, store)
	app.Client = sharedHTTPClient
	if s.clientMgr.directory != nil {
		app.Dir = s.clientMgr.directory
	}

	oauthSess, err := app.ResumeSession(ctx, did, sessionID)
	if err != nil {
		return "", fmt.Errorf("failed to resume oauth session: %w", err)
	}

	xrpcClient := buildOAuthXRPCClient(oauthSess, didStr, handle)
	s.clientMgr.SetOAuthClient(xrpcClient, oauthSess)
	s.clientMgr.SetPersist(true)

	resolvedHandle := handle
	if out, err := atproto.ServerGetSession(ctx, xrpcClient); err == nil && out != nil && out.Handle != "" {
		resolvedHandle = out.Handle
		xrpcClient.Auth.Handle = resolvedHandle
	} else if err != nil {
		return "", fmt.Errorf("oauth session verification failed: %w", err)
	}

	if resolvedHandle != "" && resolvedHandle != handle {
		_ = s.clientMgr.db.SaveOAuthAccountSession(didStr, resolvedHandle, oauthSess.Data.HostURL, sessionID)
	}
	return resolvedHandle, nil
}

func (s *AuthService) LoginWithOAuth(identifier string, remember bool) (string, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		identifier = DefaultPDSHost
	}

	ctx, cancel := s.clientMgr.NewContextTimeout(3 * time.Minute)
	defer cancel()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("failed to start local oauth callback listener: %w", err)
	}
	defer listener.Close()

	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return "", fmt.Errorf("unexpected listener address type")
	}
	callbackURL := fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", tcpAddr.Port)

	callbackCh := make(chan url.Values, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		select {
		case callbackCh <- query:
		default:
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if errCode := query.Get("error"); errCode != "" {
			errDesc := html.EscapeString(query.Get("error_description"))
			_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Mixko OAuth</title></head><body><main role="alert"><h1>Authentication cancelled or failed</h1><p>%s: %s</p><p>You may close this tab and return to Mixko.</p></main></body></html>`, html.EscapeString(errCode), errDesc)
			return
		}
		_, _ = fmt.Fprint(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Mixko OAuth</title></head><body><main role="status" aria-live="polite"><h1>Mixko authentication complete</h1><p>You can close this browser tab and return to Mixko.</p></main></body></html>`)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(listener)
	}()
	defer func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutdownCancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	startFlow := func(scopes []string) (*oauth.ClientApp, *sqliteOAuthStore, string, error) {
		cfg := oauth.NewLocalhostConfig(callbackURL, scopes)
		cfg.UserAgent = "Mixko-Desktop"
		store := newSQLiteOAuthStore(s.clientMgr.db, remember, cfg.ClientID, callbackURL)
		app := oauth.NewClientApp(&cfg, store)
		app.Client = sharedHTTPClient
		if s.clientMgr.directory != nil {
			app.Dir = s.clientMgr.directory
		}
		authURL, err := app.StartAuthFlow(ctx, identifier)
		return app, store, authURL, err
	}

	app, _, authURL, err := startFlow(defaultOAuthScopes)
	if err != nil {
		fallbackApp, _, fallbackURL, fallbackErr := startFlow(fallbackOAuthScopes)
		if fallbackErr != nil {
			return "", fmt.Errorf("failed to start oauth flow: %w (fallback: %v)", err, fallbackErr)
		}
		app = fallbackApp
		authURL = fallbackURL
	}

	s.clientMgr.EmitEvent("oauth_auth_url", authURL)
	openBrowserURL(s.clientMgr.AppContext(), authURL)

	var params url.Values
	select {
	case params = <-callbackCh:
	case <-ctx.Done():
		return "", fmt.Errorf("oauth login timed out or was cancelled: %w", ctx.Err())
	}

	sessData, err := app.ProcessCallback(ctx, params)
	if err != nil {
		return "", fmt.Errorf("oauth callback failed: %w", err)
	}

	oauthSess, err := app.ResumeSession(ctx, sessData.AccountDID, sessData.SessionID)
	if err != nil {
		return "", fmt.Errorf("failed to initialize oauth session: %w", err)
	}

	didStr := sessData.AccountDID.String()
	handle := didStr
	if s.clientMgr.directory != nil {
		if ident, lookupErr := s.clientMgr.directory.LookupDID(ctx, sessData.AccountDID); lookupErr == nil && ident != nil && ident.Handle != "" && ident.Handle != syntax.HandleInvalid {
			handle = ident.Handle.String()
		}
	}

	xrpcClient := buildOAuthXRPCClient(oauthSess, didStr, handle)
	if sessionOut, err := atproto.ServerGetSession(ctx, xrpcClient); err == nil && sessionOut != nil && sessionOut.Handle != "" {
		handle = sessionOut.Handle
		xrpcClient.Auth.Handle = handle
	}

	s.clientMgr.SetOAuthClient(xrpcClient, oauthSess)
	s.clientMgr.SetPersist(remember)

	if remember {
		if err := s.clientMgr.db.SaveOAuthAccountSession(didStr, handle, sessData.HostURL, sessData.SessionID); err != nil {
			return "", fmt.Errorf("failed to persist oauth account session: %w", err)
		}
	} else {
		_ = s.clientMgr.db.ClearSession()
	}

	return handle, nil
}

func (s *AuthService) revokeActiveOAuthSession(ctx context.Context, didStr, sessionID string) error {
	if sess := s.clientMgr.GetOAuthSession(); sess != nil {
		var revokeErr error
		if sess.Data != nil && sess.Data.AuthServerRevocationEndpoint != "" {
			revokeErr = sess.RevokeSession(ctx)
		}
		var delErr error
		if didStr != "" && sessionID != "" && s.clientMgr.db != nil {
			delErr = s.clientMgr.db.DeleteOAuthSessionData(didStr, sessionID)
		}
		return errors.Join(revokeErr, delErr)
	}
	if didStr != "" && sessionID != "" && s.clientMgr.db != nil {
		return s.clientMgr.db.DeleteOAuthSessionData(didStr, sessionID)
	}
	return nil
}
