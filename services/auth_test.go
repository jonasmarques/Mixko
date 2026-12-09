package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"mixko/database"

	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
	"github.com/bluesky-social/indigo/atproto/syntax"
	"github.com/bluesky-social/indigo/xrpc"
)

func TestSQLiteOAuthStoreAndRoundTripper(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "oauth_rt.sqlite")
	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	privKey, err := atcrypto.GeneratePrivateKeyP256()
	if err != nil {
		t.Fatalf("GeneratePrivateKeyP256: %v", err)
	}

	var attempts int32
	var receivedBody string
	var sawChatProxy bool
	var sawDPoP bool

	pdsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		dpop := r.Header.Get("DPoP")
		if strings.HasPrefix(auth, "DPoP ") && dpop != "" {
			sawDPoP = true
		}

		if r.URL.Path == "/xrpc/com.atproto.repo.createRecord" {
			n := atomic.AddInt32(&attempts, 1)
			b, _ := io.ReadAll(r.Body)
			if n == 1 {
				w.Header().Set("WWW-Authenticate", `DPoP error="use_dpop_nonce"`)
				w.Header().Set("DPoP-Nonce", "nonce-next-123")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			receivedBody = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"uri":"at://did:plc:test/app.bsky.feed.post/1","cid":"bafy1"}`))
			return
		}

		if r.URL.Path == "/xrpc/chat.bsky.convo.listConvos" {
			if r.Header.Get("atproto-proxy") == "did:web:api.bsky.chat#bsky_chat" {
				sawChatProxy = true
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"convos":[]}`))
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	defer pdsSrv.Close()

	did := syntax.DID("did:plc:oauthtestuser1234567890")
	cfg := oauth.NewLocalhostConfig("http://127.0.0.1:43210/oauth/callback", defaultOAuthScopes)
	store := newSQLiteOAuthStore(db, true, cfg.ClientID, cfg.CallbackURL)

	sessData := oauth.ClientSessionData{
		AccountDID:              did,
		SessionID:               "state-abc",
		HostURL:                 pdsSrv.URL,
		AuthServerURL:           pdsSrv.URL,
		AuthServerTokenEndpoint: pdsSrv.URL + "/oauth/token",
		Scopes:                  defaultOAuthScopes,
		AccessToken:             "oauth-access-token",
		RefreshToken:            "oauth-refresh-token",
		DPoPHostNonce:           "nonce-initial",
		DPoPPrivateKeyMultibase: privKey.Multibase(),
	}
	if err := store.SaveSession(context.Background(), sessData); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	persisted, err := store.loadPersistedSession(did, "state-abc")
	if err != nil {
		t.Fatalf("loadPersistedSession: %v", err)
	}
	if persisted.ClientID != cfg.ClientID || persisted.CallbackURL != cfg.CallbackURL {
		t.Fatalf("persisted metadata mismatch: %+v", persisted)
	}

	oauthSess := &oauth.ClientSession{
		Client:         pdsSrv.Client(),
		Config:         &cfg,
		Data:           &persisted.Session,
		DPoPPrivateKey: privKey,
		PersistSessionCallback: func(ctx context.Context, data *oauth.ClientSessionData) {
			_ = store.SaveSession(ctx, *data)
		},
	}

	xrpcClient := buildOAuthXRPCClient(oauthSess, did.String(), "oauth.bsky.social")
	var createOut map[string]interface{}
	err = xrpcClient.Do(context.Background(), xrpc.Procedure, "application/json", "com.atproto.repo.createRecord", nil, map[string]string{"text": "hello dpop"}, &createOut)
	if err != nil {
		t.Fatalf("OAuth POST with DPoP nonce retry failed: %v", err)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("expected 2 attempts (DPoP nonce retry), got %d", attempts)
	}
	if !strings.Contains(receivedBody, "hello dpop") {
		t.Fatalf("retried request lost body: %q", receivedBody)
	}
	if !sawDPoP {
		t.Fatal("expected DPoP authorization header")
	}

	origChatHost := chatServiceHost
	chatServiceHost = "https://api.bsky.chat"
	defer func() { chatServiceHost = origChatHost }()

	chatXRPC := chatClient(xrpcClient)
	var convosOut map[string]interface{}
	if err := chatXRPC.Do(context.Background(), xrpc.Query, "", "chat.bsky.convo.listConvos", nil, nil, &convosOut); err != nil {
		t.Fatalf("OAuth proxied chat request failed: %v", err)
	}
	if !sawChatProxy {
		t.Fatal("expected chat request under OAuth to be proxied to PDS with atproto-proxy header")
	}
}

func TestAccountLifecycleAndIdentityEndpoints(t *testing.T) {
	var called map[string]int = make(map[string]int)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called[r.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.describeServer":
			_, _ = w.Write([]byte(`{"did":"did:web:pds.example","availableUserDomains":[".pds.example"],"inviteCodeRequired":true,"contact":{"email":"admin@pds.example"},"links":{"privacyPolicy":"https://pds.example/privacy"}}`))
		case "/xrpc/com.atproto.temp.checkHandleAvailability":
			handle := r.URL.Query().Get("handle")
			if handle == "taken.pds.example" {
				_, _ = w.Write([]byte(`{"handle":"taken.pds.example","result":{"$type":"com.atproto.temp.checkHandleAvailability#resultUnavailable","suggestions":[{"handle":"taken1.pds.example","method":"suffix"}]}}`))
			} else {
				_, _ = w.Write([]byte(`{"handle":"free.pds.example","result":{"$type":"com.atproto.temp.checkHandleAvailability#resultAvailable"}}`))
			}
		case "/xrpc/com.atproto.server.createAccount":
			_, _ = w.Write([]byte(`{"did":"did:plc:newuser123","handle":"free.pds.example","accessJwt":"acc-new","refreshJwt":"ref-new"}`))
		case "/xrpc/com.atproto.server.activateAccount",
			"/xrpc/com.atproto.server.requestEmailConfirmation",
			"/xrpc/com.atproto.server.confirmEmail",
			"/xrpc/com.atproto.server.requestAccountDelete",
			"/xrpc/com.atproto.server.deleteAccount",
			"/xrpc/com.atproto.identity.requestPlcOperationSignature":
			w.WriteHeader(http.StatusOK)
		case "/xrpc/com.atproto.identity.refreshIdentity":
			_, _ = w.Write([]byte(`{"did":"did:plc:newuser123","handle":"free.pds.example","didDoc":{"service":[{"id":"#atproto_pds","serviceEndpoint":"https://pds.example"}]}}`))
		case "/xrpc/com.atproto.server.checkAccountStatus":
			_, _ = w.Write([]byte(`{"activated":true,"validDid":true,"repoCommit":"cid1","repoRev":"rev1","repoBlocks":12,"indexedRecords":5,"privateStateValues":1,"expectedBlobs":2,"importedBlobs":1}`))
		case "/xrpc/com.atproto.repo.listMissingBlobs":
			_, _ = w.Write([]byte(`{"blobs":[{"cid":"bafymissing1","recordUri":"at://did:plc:newuser123/app.bsky.feed.post/1"}]}`))
		case "/xrpc/com.atproto.sync.listBlobs":
			_, _ = w.Write([]byte(`{"cids":["bafy1","bafy2"]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	db, err := database.InitDB(filepath.Join(t.TempDir(), "lifecycle.sqlite"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	cm := NewATClient(db)
	auth := NewAuthService(cm)

	desc, err := auth.DescribeServer(srv.URL)
	if err != nil {
		t.Fatalf("DescribeServer: %v", err)
	}
	if !desc.InviteCodeRequired || desc.DID != "did:web:pds.example" || len(desc.AvailableUserDomains) != 1 {
		t.Fatalf("unexpected server description: %+v", desc)
	}

	avail, err := auth.CheckHandleAvailability(srv.URL, "free.pds.example")
	if err != nil || !avail.Available {
		t.Fatalf("CheckHandleAvailability(free) = %+v, %v", avail, err)
	}
	unavail, err := auth.CheckHandleAvailability(srv.URL, "taken.pds.example")
	if err != nil || unavail.Available || len(unavail.Suggestions) != 1 {
		t.Fatalf("CheckHandleAvailability(taken) = %+v, %v", unavail, err)
	}

	handle, err := auth.CreateAccount(&CreateAccountInputDTO{
		PDSHost:    srv.URL,
		Handle:     "free.pds.example",
		Email:      "user@example.com",
		Password:   "strongpass",
		InviteCode: "inv-1",
		Remember:   true,
	})
	if err != nil || handle != "free.pds.example" {
		t.Fatalf("CreateAccount = %q, %v", handle, err)
	}

	if err := auth.ActivateAccount(); err != nil {
		t.Fatalf("ActivateAccount: %v", err)
	}
	if err := auth.RequestEmailConfirmation(); err != nil {
		t.Fatalf("RequestEmailConfirmation: %v", err)
	}
	if err := auth.ConfirmEmail("user@example.com", "email-tok"); err != nil {
		t.Fatalf("ConfirmEmail: %v", err)
	}
	if err := auth.RequestPLCOperationSignature(); err != nil {
		t.Fatalf("RequestPLCOperationSignature: %v", err)
	}

	ident, err := auth.RefreshIdentity("")
	if err != nil || ident.PDS != "https://pds.example" {
		t.Fatalf("RefreshIdentity = %+v, %v", ident, err)
	}

	migStatus, err := auth.GetPDSMigrationStatus()
	if err != nil || migStatus.MissingBlobCount != 1 || migStatus.TotalBlobs != 2 || !migStatus.AccountStatus.Activated {
		t.Fatalf("GetPDSMigrationStatus = %+v, %v", migStatus, err)
	}

	if err := auth.RequestAccountDelete(); err != nil {
		t.Fatalf("RequestAccountDelete: %v", err)
	}
	if err := auth.DeleteAccount("strongpass", "del-tok"); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}

	sess, _ := db.GetSession()
	if sess.DID != "" {
		t.Fatalf("expected session cleared after DeleteAccount, got %+v", sess)
	}
}

func TestMigratePDSAccountEndToEnd(t *testing.T) {
	var targetImportedCAR []byte
	var targetUploadedBlobs int
	var targetPLCSubmitted bool
	var targetActivated bool
	var sourceDeactivated bool

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.describeServer":
			_, _ = w.Write([]byte(`{"did":"did:web:newpds.example","availableUserDomains":[".newpds.example"]}`))
		case "/xrpc/com.atproto.server.createAccount":
			_, _ = w.Write([]byte(`{"did":"did:plc:migrateuser","handle":"alice.newpds.example","accessJwt":"target-acc","refreshJwt":"target-ref"}`))
		case "/xrpc/com.atproto.repo.importRepo":
			targetImportedCAR, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		case "/xrpc/com.atproto.repo.listMissingBlobs":
			_, _ = w.Write([]byte(`{"blobs":[{"cid":"bafkreihdwdcefgh4dqkjv67uzcmw7ojee6xedzdetojuzjevtenxquvyku","recordUri":"at://did:plc:migrateuser/app.bsky.feed.post/1"}]}`))
		case "/xrpc/com.atproto.repo.uploadBlob":
			targetUploadedBlobs++
			_, _ = w.Write([]byte(`{"blob":{"$type":"blob","ref":{"$link":"bafkreihdwdcefgh4dqkjv67uzcmw7ojee6xedzdetojuzjevtenxquvyku"},"mimeType":"image/jpeg","size":4}}`))
		case "/xrpc/app.bsky.actor.putPreferences":
			w.WriteHeader(http.StatusOK)
		case "/xrpc/com.atproto.identity.getRecommendedDidCredentials":
			_, _ = w.Write([]byte(`{"alsoKnownAs":["at://alice.newpds.example"],"rotationKeys":["did:key:zNewKey"],"services":{"atproto_pds":{"type":"AtprotoPersonalDataServer","endpoint":"https://newpds.example"}},"verificationMethods":{"atproto":"did:key:zVerifyKey"}}`))
		case "/xrpc/com.atproto.identity.submitPlcOperation":
			targetPLCSubmitted = true
			w.WriteHeader(http.StatusOK)
		case "/xrpc/com.atproto.server.activateAccount":
			targetActivated = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer targetSrv.Close()

	sourceSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/xrpc/com.atproto.server.getServiceAuth":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"svc-auth-jwt"}`))
		case "/xrpc/com.atproto.sync.getRepo":
			w.Header().Set("Content-Type", "application/vnd.ipld.car")
			_, _ = w.Write([]byte("CAR-DATA-BYTES"))
		case "/xrpc/com.atproto.sync.getBlob":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("BLOB"))
		case "/xrpc/app.bsky.actor.getPreferences":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"preferences":[]}`))
		case "/xrpc/com.atproto.identity.signPlcOperation":
			var body map[string]interface{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["token"] != "PLC-EMAIL-TOKEN" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"operation":{"type":"plc_operation","sig":"signed"}}`))
		case "/xrpc/com.atproto.server.deactivateAccount":
			sourceDeactivated = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer sourceSrv.Close()

	db, err := database.InitDB(filepath.Join(t.TempDir(), "migrate.sqlite"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	cm := NewATClient(db)
	cm.SetClient(&xrpc.Client{
		Client: sourceSrv.Client(),
		Host:   sourceSrv.URL,
		Auth: &xrpc.AuthInfo{
			Did:       "did:plc:migrateuser",
			Handle:    "alice.oldpds.example",
			AccessJwt: "source-acc",
		},
	})
	auth := NewAuthService(cm)

	res, err := auth.MigratePDSAccount(&PDSMigrationInputDTO{
		TargetPDS:        targetSrv.URL,
		Handle:           "alice.newpds.example",
		Email:            "alice@example.com",
		Password:         "new-pass",
		PLCToken:         "PLC-EMAIL-TOKEN",
		DeactivateSource: true,
	})
	if err != nil {
		t.Fatalf("MigratePDSAccount: %v", err)
	}
	if string(targetImportedCAR) != "CAR-DATA-BYTES" || res.ImportedRepoBytes != len("CAR-DATA-BYTES") {
		t.Fatalf("CAR mismatch: %q, res=%+v", string(targetImportedCAR), res)
	}
	if targetUploadedBlobs != 1 || res.TransferredBlobs != 1 || !targetPLCSubmitted || !targetActivated || !sourceDeactivated {
		t.Fatalf("migration flags mismatch: %+v", res)
	}

	sess, _ := db.GetSession()
	if sess.PDSHost != targetSrv.URL || sess.Handle != "alice.newpds.example" {
		t.Fatalf("expected active session updated to target PDS, got %+v", sess)
	}
}
