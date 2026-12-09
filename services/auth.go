package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/bluesky-social/indigo/api/atproto"
	"github.com/bluesky-social/indigo/api/bsky"
	"github.com/bluesky-social/indigo/xrpc"
)

type AuthService struct {
	clientMgr *ATClient
}

func NewAuthService(clientMgr *ATClient) *AuthService {
	return &AuthService{
		clientMgr: clientMgr,
	}
}

// CheckSession loads the stored session and verifies it against the PDS,
// refreshing the token if needed.
func (s *AuthService) CheckSession(ctx context.Context) (bool, error) {
	session, err := s.clientMgr.db.GetSession()
	if err != nil {
		return false, err
	}

	if session.AuthType == "oauth" && session.DID != "" && session.OAuthSessionID != "" {
		if _, err := s.resumeOAuthSession(ctx, session.DID, session.Handle, session.OAuthSessionID); err != nil {
			return false, fmt.Errorf("oauth session invalid or expired: %w", err)
		}
		return true, nil
	}

	if session.AccessJwt == "" {
		return false, nil
	}

	host := session.PDSHost
	if host == "" {
		host = s.clientMgr.ResolvePDSHost(ctx, session.DID)
	}

	client := &xrpc.Client{
		Host: host,
		Auth: &xrpc.AuthInfo{
			Did:        session.DID,
			Handle:     session.Handle,
			AccessJwt:  session.AccessJwt,
			RefreshJwt: session.RefreshJwt,
		},
	}

	s.clientMgr.SetClient(client)
	s.clientMgr.SetPersist(true)

	err = s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		_, err := atproto.ServerGetSession(ctx, c)
		return err
	})

	if err != nil {
		return false, fmt.Errorf("session invalid or expired: %w", err)
	}

	return true, nil
}

func (s *AuthService) RestoreSession() (string, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	ok, err := s.CheckSession(ctx)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}

	session, err := s.clientMgr.db.GetSession()
	return session.Handle, err
}

func (s *AuthService) LoginWithFactor(identifier, password, authFactorToken string, remember bool) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	// Resolve where this account actually lives instead of assuming the
	// flagship PDS, so self-hosted accounts can log in.
	host := s.clientMgr.ResolvePDSHost(ctx, identifier)

	client := &xrpc.Client{Host: host}

	input := &atproto.ServerCreateSession_Input{
		Identifier: identifier,
		Password:   password,
	}
	trimmedToken := strings.TrimSpace(authFactorToken)
	if trimmedToken != "" {
		input.AuthFactorToken = &trimmedToken
	}

	output, err := atproto.ServerCreateSession(ctx, client, input)
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}

	client.Auth = &xrpc.AuthInfo{
		AccessJwt:  output.AccessJwt,
		RefreshJwt: output.RefreshJwt,
		Did:        output.Did,
		Handle:     output.Handle,
	}

	s.clientMgr.SetClient(client)
	s.clientMgr.SetPersist(remember)

	if remember {
		err = s.clientMgr.db.SaveSession(output.Did, output.Handle, output.AccessJwt, output.RefreshJwt, host)
		if err != nil {
			return fmt.Errorf("failed to save session to DB: %w", err)
		}
	} else {
		_ = s.clientMgr.db.ClearSession()
	}

	return nil
}

func (s *AuthService) Logout() error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	var currentDID, authType, oauthSessID string
	if sess, err := s.clientMgr.db.GetSession(); err == nil {
		currentDID = sess.DID
		authType = sess.AuthType
		oauthSessID = sess.OAuthSessionID
	}

	if authType == "oauth" || s.clientMgr.GetOAuthSession() != nil {
		_ = s.revokeActiveOAuthSession(ctx, currentDID, oauthSessID)
	} else {
		_ = s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
			return atproto.ServerDeleteSession(ctx, c)
		})
	}

	if currentDID != "" {
		_ = s.clientMgr.db.RemoveSavedAccount(currentDID)
	}
	s.clientMgr.SetClient(nil)
	return s.clientMgr.db.ClearSession()
}

func (s *AuthService) ListAccounts() ([]SavedAccountDTO, error) {
	accounts, err := s.clientMgr.db.GetSavedAccounts()
	if err != nil {
		return nil, err
	}
	out := make([]SavedAccountDTO, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, SavedAccountDTO{
			DID:      a.DID,
			Handle:   a.Handle,
			IsActive: a.IsActive,
			AuthType: a.AuthType,
		})
	}
	return out, nil
}

func (s *AuthService) SwitchAccount(did string) (string, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	sess, err := s.clientMgr.db.SwitchAccount(did)
	if err != nil {
		return "", err
	}

	ok, err := s.CheckSession(ctx)
	if err != nil || !ok {
		return "", fmt.Errorf("failed to activate account session: %w", err)
	}
	return sess.Handle, nil
}

func (s *AuthService) RemoveAccount(did string) error {
	return s.clientMgr.db.RemoveSavedAccount(did)
}

func (s *AuthService) RequestPasswordReset(email string) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	host := DefaultPDSHost
	if sess, err := s.clientMgr.db.GetSession(); err == nil && sess.PDSHost != "" {
		host = sess.PDSHost
	}
	client := &xrpc.Client{Host: host}
	return atproto.ServerRequestPasswordReset(ctx, client, &atproto.ServerRequestPasswordReset_Input{
		Email: strings.TrimSpace(email),
	})
}

func (s *AuthService) ResetPassword(token, newPassword string) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	host := DefaultPDSHost
	if sess, err := s.clientMgr.db.GetSession(); err == nil && sess.PDSHost != "" {
		host = sess.PDSHost
	}
	client := &xrpc.Client{Host: host}
	return atproto.ServerResetPassword(ctx, client, &atproto.ServerResetPassword_Input{
		Token:    strings.TrimSpace(token),
		Password: newPassword,
	})
}

func (s *AuthService) ListAppPasswords() ([]AppPasswordDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	var out []AppPasswordDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		res, err := atproto.ServerListAppPasswords(ctx, c)
		if err != nil {
			return err
		}
		out = make([]AppPasswordDTO, 0, len(res.Passwords))
		for _, p := range res.Passwords {
			if p == nil {
				continue
			}
			priv := p.Privileged != nil && *p.Privileged
			out = append(out, AppPasswordDTO{
				Name:       p.Name,
				CreatedAt:  p.CreatedAt,
				Privileged: priv,
			})
		}
		return nil
	})
	return out, err
}

func (s *AuthService) CreateAppPassword(name string, privileged bool) (*AppPasswordDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	var out *AppPasswordDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		res, err := atproto.ServerCreateAppPassword(ctx, c, &atproto.ServerCreateAppPassword_Input{
			Name:       strings.TrimSpace(name),
			Privileged: &privileged,
		})
		if err != nil {
			return err
		}
		priv := res.Privileged != nil && *res.Privileged
		out = &AppPasswordDTO{
			Name:       res.Name,
			Password:   res.Password,
			CreatedAt:  res.CreatedAt,
			Privileged: priv,
		}
		return nil
	})
	return out, err
}

func (s *AuthService) RevokeAppPassword(name string) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.ServerRevokeAppPassword(ctx, c, &atproto.ServerRevokeAppPassword_Input{
			Name: strings.TrimSpace(name),
		})
	})
}

func (s *AuthService) RequestEmailUpdate() (bool, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	var tokenRequired bool
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		res, err := atproto.ServerRequestEmailUpdate(ctx, c)
		if err != nil {
			return err
		}
		tokenRequired = res.TokenRequired
		return nil
	})
	return tokenRequired, err
}

func (s *AuthService) UpdateEmail(email, token string) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		in := &atproto.ServerUpdateEmail_Input{
			Email: strings.TrimSpace(email),
		}
		trimmedToken := strings.TrimSpace(token)
		if trimmedToken != "" {
			in.Token = &trimmedToken
		}
		return atproto.ServerUpdateEmail(ctx, c, in)
	})
}

func (s *AuthService) DeactivateAccount() error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.ServerDeactivateAccount(ctx, c, &atproto.ServerDeactivateAccount_Input{})
	})
	if err != nil {
		return err
	}
	return s.Logout()
}

func (s *AuthService) CheckAccountStatus() (*AccountStatusDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	var out *AccountStatusDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		res, err := atproto.ServerCheckAccountStatus(ctx, c)
		if err != nil {
			return err
		}
		out = &AccountStatusDTO{
			Activated:          res.Activated,
			ValidDid:           res.ValidDid,
			RepoCommit:         res.RepoCommit,
			RepoRev:            res.RepoRev,
			RepoBlocks:         res.RepoBlocks,
			IndexedRecords:     res.IndexedRecords,
			PrivateStateValues: res.PrivateStateValues,
			ExpectedBlobs:      res.ExpectedBlobs,
			ImportedBlobs:      res.ImportedBlobs,
		}
		return nil
	})
	return out, err
}

func (s *AuthService) DescribeServer(pdsHost string) (*ServerDescriptionDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	host := normalizePDSHost(pdsHost)
	if host == "" {
		host = DefaultPDSHost
	}
	client := &xrpc.Client{
		Client: sharedHTTPClient,
		Host:   host,
	}

	res, err := atproto.ServerDescribeServer(ctx, client)
	if err != nil {
		return nil, err
	}

	dto := &ServerDescriptionDTO{
		DID:                       res.Did,
		AvailableUserDomains:      res.AvailableUserDomains,
		InviteCodeRequired:        res.InviteCodeRequired != nil && *res.InviteCodeRequired,
		PhoneVerificationRequired: res.PhoneVerificationRequired != nil && *res.PhoneVerificationRequired,
	}
	if res.Links != nil {
		if res.Links.PrivacyPolicy != nil {
			dto.PrivacyPolicyURL = *res.Links.PrivacyPolicy
		}
		if res.Links.TermsOfService != nil {
			dto.TermsOfServiceURL = *res.Links.TermsOfService
		}
	}
	if res.Contact != nil && res.Contact.Email != nil {
		dto.ContactEmail = *res.Contact.Email
	}
	if res.BlobUploadLimit != nil {
		dto.BlobUploadLimit = *res.BlobUploadLimit
	}
	return dto, nil
}

func (s *AuthService) CheckHandleAvailability(pdsHost, handle string) (*HandleAvailabilityDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	handle = strings.TrimSpace(strings.TrimPrefix(handle, "@"))
	if handle == "" {
		return nil, fmt.Errorf("handle is required")
	}
	host := normalizePDSHost(pdsHost)
	if host == "" {
		host = DefaultPDSHost
	}
	client := &xrpc.Client{
		Client: sharedHTTPClient,
		Host:   host,
	}

	res, err := atproto.TempCheckHandleAvailability(ctx, client, "", "", handle)
	if err != nil {
		return nil, err
	}

	dto := &HandleAvailabilityDTO{
		Handle: res.Handle,
	}
	if res.Result != nil {
		if res.Result.TempCheckHandleAvailability_ResultAvailable != nil {
			dto.Available = true
		} else if res.Result.TempCheckHandleAvailability_ResultUnavailable != nil {
			dto.Available = false
			for _, sug := range res.Result.TempCheckHandleAvailability_ResultUnavailable.Suggestions {
				if sug != nil && sug.Handle != "" {
					dto.Suggestions = append(dto.Suggestions, sug.Handle)
				}
			}
		}
	}
	return dto, nil
}

func (s *AuthService) CreateAccount(input *CreateAccountInputDTO) (string, error) {
	if input == nil {
		return "", fmt.Errorf("account input is required")
	}
	handle := strings.TrimSpace(strings.TrimPrefix(input.Handle, "@"))
	email := strings.TrimSpace(input.Email)
	if handle == "" || email == "" || input.Password == "" {
		return "", fmt.Errorf("handle, email, and password are required")
	}

	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	host := normalizePDSHost(input.PDSHost)
	if host == "" {
		host = DefaultPDSHost
	}
	client := &xrpc.Client{
		Client: sharedHTTPClient,
		Host:   host,
	}

	req := &atproto.ServerCreateAccount_Input{
		Handle:   handle,
		Email:    &email,
		Password: &input.Password,
	}
	if code := strings.TrimSpace(input.InviteCode); code != "" {
		req.InviteCode = &code
	}
	if vCode := strings.TrimSpace(input.VerificationCode); vCode != "" {
		req.VerificationCode = &vCode
	}
	if vPhone := strings.TrimSpace(input.VerificationPhone); vPhone != "" {
		req.VerificationPhone = &vPhone
	}
	if recKey := strings.TrimSpace(input.RecoveryKey); recKey != "" {
		req.RecoveryKey = &recKey
	}

	out, err := atproto.ServerCreateAccount(ctx, client, req)
	if err != nil {
		return "", fmt.Errorf("account creation failed: %w", err)
	}

	client.Auth = &xrpc.AuthInfo{
		AccessJwt:  out.AccessJwt,
		RefreshJwt: out.RefreshJwt,
		Did:        out.Did,
		Handle:     out.Handle,
	}

	s.clientMgr.SetClient(client)
	s.clientMgr.SetPersist(input.Remember)

	if input.Remember {
		if err := s.clientMgr.db.SaveSession(out.Did, out.Handle, out.AccessJwt, out.RefreshJwt, host); err != nil {
			return "", fmt.Errorf("failed to save new account session: %w", err)
		}
	} else {
		_ = s.clientMgr.db.ClearSession()
	}

	return out.Handle, nil
}

func (s *AuthService) ActivateAccount() error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.ServerActivateAccount(ctx, c)
	})
}

func (s *AuthService) RequestEmailConfirmation() error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.ServerRequestEmailConfirmation(ctx, c)
	})
}

func (s *AuthService) ConfirmEmail(email, token string) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	email = strings.TrimSpace(email)
	token = strings.TrimSpace(token)
	if email == "" || token == "" {
		return fmt.Errorf("email and confirmation token are required")
	}

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.ServerConfirmEmail(ctx, c, &atproto.ServerConfirmEmail_Input{
			Email: email,
			Token: token,
		})
	})
}

func (s *AuthService) RequestAccountDelete() error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.ServerRequestAccountDelete(ctx, c)
	})
}

func (s *AuthService) DeleteAccount(password, token string) error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	token = strings.TrimSpace(token)
	if password == "" || token == "" {
		return fmt.Errorf("password and deletion token are required")
	}

	var deletedDID string
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		if c.Auth == nil || c.Auth.Did == "" {
			return fmt.Errorf("not authenticated")
		}
		deletedDID = c.Auth.Did
		return atproto.ServerDeleteAccount(ctx, c, &atproto.ServerDeleteAccount_Input{
			Did:      c.Auth.Did,
			Password: password,
			Token:    token,
		})
	})
	if err != nil {
		return err
	}

	if deletedDID != "" {
		_ = s.clientMgr.db.RemoveSavedAccount(deletedDID)
	}
	s.clientMgr.SetClient(nil)
	return s.clientMgr.db.ClearSession()
}

func extractPDSFromDidDoc(didDoc interface{}) string {
	docMap, ok := didDoc.(map[string]interface{})
	if !ok {
		return ""
	}
	services, ok := docMap["service"].([]interface{})
	if !ok {
		return ""
	}
	for _, item := range services {
		svc, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		if id, _ := svc["id"].(string); id == "#atproto_pds" {
			if endpoint, _ := svc["serviceEndpoint"].(string); endpoint != "" {
				return endpoint
			}
		}
	}
	return ""
}

func (s *AuthService) RefreshIdentity(actor string) (*IdentityInfoDTO, error) {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	actor = strings.TrimSpace(strings.TrimPrefix(actor, "@"))
	var out *IdentityInfoDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		target := actor
		if target == "" {
			if c.Auth == nil || c.Auth.Did == "" {
				return fmt.Errorf("actor identifier is required")
			}
			target = c.Auth.Did
		}
		res, err := atproto.IdentityRefreshIdentity(ctx, c, &atproto.IdentityRefreshIdentity_Input{
			Identifier: target,
		})
		if err != nil {
			return err
		}
		pds := extractPDSFromDidDoc(res.DidDoc)
		if res.Did != "" && pds != "" {
			CachePDSHost(res.Did, pds)
		}
		if res.Did != "" && res.Handle != "" && res.Handle != "handle.invalid" {
			CacheDID(res.Did, res.Handle)
		}
		out = &IdentityInfoDTO{
			DID:    res.Did,
			Handle: res.Handle,
			PDS:    pds,
		}
		return nil
	})
	return out, err
}

func (s *AuthService) GetPDSMigrationStatus() (*PDSMigrationStatusDTO, error) {
	ctx, cancel := s.clientMgr.NewContextTimeout(45 * time.Second)
	defer cancel()

	var out *PDSMigrationStatusDTO
	err := s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		if c.Auth == nil || c.Auth.Did == "" {
			return fmt.Errorf("not authenticated")
		}
		statusRes, err := atproto.ServerCheckAccountStatus(ctx, c)
		if err != nil {
			return err
		}
		statusDTO := &AccountStatusDTO{
			Activated:          statusRes.Activated,
			ValidDid:           statusRes.ValidDid,
			RepoCommit:         statusRes.RepoCommit,
			RepoRev:            statusRes.RepoRev,
			RepoBlocks:         statusRes.RepoBlocks,
			IndexedRecords:     statusRes.IndexedRecords,
			PrivateStateValues: statusRes.PrivateStateValues,
			ExpectedBlobs:      statusRes.ExpectedBlobs,
			ImportedBlobs:      statusRes.ImportedBlobs,
		}

		missingSet := make(map[string]struct{})
		var missingCIDs []string
		cursor := ""
		for range 20 {
			missingRes, err := atproto.RepoListMissingBlobs(ctx, c, cursor, 500)
			if err != nil {
				break
			}
			for _, b := range missingRes.Blobs {
				if b == nil || b.Cid == "" {
					continue
				}
				if _, dup := missingSet[b.Cid]; !dup {
					missingSet[b.Cid] = struct{}{}
					missingCIDs = append(missingCIDs, b.Cid)
				}
			}
			if missingRes.Cursor == nil || *missingRes.Cursor == "" {
				break
			}
			cursor = *missingRes.Cursor
		}

		totalBlobs := 0
		blobCursor := ""
		for range 20 {
			blobRes, err := atproto.SyncListBlobs(ctx, c, blobCursor, c.Auth.Did, 500, "")
			if err != nil {
				break
			}
			totalBlobs += len(blobRes.Cids)
			if blobRes.Cursor == nil || *blobRes.Cursor == "" {
				break
			}
			blobCursor = *blobRes.Cursor
		}

		out = &PDSMigrationStatusDTO{
			AccountStatus:    statusDTO,
			MissingBlobCount: len(missingCIDs),
			MissingBlobCIDs:  missingCIDs,
			TotalBlobs:       totalBlobs,
		}
		return nil
	})
	return out, err
}

func (s *AuthService) RequestPLCOperationSignature() error {
	ctx, cancel := s.clientMgr.NewContext()
	defer cancel()

	return s.clientMgr.WithClient(ctx, func(c *xrpc.Client) error {
		return atproto.IdentityRequestPlcOperationSignature(ctx, c)
	})
}

func (s *AuthService) MigratePDSAccount(input *PDSMigrationInputDTO) (*PDSMigrationResultDTO, error) {
	if input == nil {
		return nil, fmt.Errorf("migration input is required")
	}
	targetHost := normalizePDSHost(input.TargetPDS)
	handle := strings.TrimSpace(strings.TrimPrefix(input.Handle, "@"))
	email := strings.TrimSpace(input.Email)
	plcToken := strings.TrimSpace(input.PLCToken)
	if targetHost == "" || handle == "" || email == "" || input.Password == "" || plcToken == "" {
		return nil, fmt.Errorf("targetPds, handle, email, password, and plcToken are required")
	}

	ctx, cancel := s.clientMgr.NewContextTimeout(5 * time.Minute)
	defer cancel()

	var result *PDSMigrationResultDTO
	var newTargetClient *xrpc.Client
	var newAccessJwt, newRefreshJwt, migratedDID, migratedHandle string

	err := s.clientMgr.WithClient(ctx, func(sourceClient *xrpc.Client) error {
		if sourceClient.Auth == nil || sourceClient.Auth.Did == "" {
			return fmt.Errorf("source session not authenticated")
		}
		did := sourceClient.Auth.Did

		targetAnon := &xrpc.Client{
			Client: sharedHTTPClient,
			Host:   targetHost,
		}
		targetDesc, err := atproto.ServerDescribeServer(ctx, targetAnon)
		if err != nil {
			return fmt.Errorf("failed to describe target PDS: %w", err)
		}

		svcAuth, err := atproto.ServerGetServiceAuth(
			ctx,
			sourceClient,
			targetDesc.Did,
			time.Now().Add(5*time.Minute).Unix(),
			"com.atproto.server.createAccount",
		)
		if err != nil {
			return fmt.Errorf("failed to get service auth from source PDS: %w", err)
		}

		targetCreateClient := &xrpc.Client{
			Client: sharedHTTPClient,
			Host:   targetHost,
			Auth: &xrpc.AuthInfo{
				AccessJwt: svcAuth.Token,
			},
		}

		createReq := &atproto.ServerCreateAccount_Input{
			Did:      &did,
			Handle:   handle,
			Email:    &email,
			Password: &input.Password,
		}
		if code := strings.TrimSpace(input.InviteCode); code != "" {
			createReq.InviteCode = &code
		}

		createOut, createErr := atproto.ServerCreateAccount(ctx, targetCreateClient, createReq)
		if createErr != nil {
			sessOut, sessErr := atproto.ServerCreateSession(ctx, targetAnon, &atproto.ServerCreateSession_Input{
				Identifier: did,
				Password:   input.Password,
			})
			if sessErr != nil {
				return fmt.Errorf("failed to create or resume account on target PDS: %w (login fallback: %v)", createErr, sessErr)
			}
			newAccessJwt = sessOut.AccessJwt
			newRefreshJwt = sessOut.RefreshJwt
			migratedDID = sessOut.Did
			migratedHandle = sessOut.Handle
		} else {
			newAccessJwt = createOut.AccessJwt
			newRefreshJwt = createOut.RefreshJwt
			migratedDID = createOut.Did
			migratedHandle = createOut.Handle
		}

		targetClient := &xrpc.Client{
			Client: sharedHTTPClient,
			Host:   targetHost,
			Auth: &xrpc.AuthInfo{
				Did:        migratedDID,
				Handle:     migratedHandle,
				AccessJwt:  newAccessJwt,
				RefreshJwt: newRefreshJwt,
			},
		}
		newTargetClient = targetClient

		carBytes, err := atproto.SyncGetRepo(ctx, sourceClient, did, "")
		if err != nil {
			return fmt.Errorf("failed to export repository from source PDS: %w", err)
		}
		if err := atproto.RepoImportRepo(ctx, targetClient, bytes.NewReader(carBytes)); err != nil {
			return fmt.Errorf("failed to import repository to target PDS: %w", err)
		}

		transferredBlobs := 0
		failedBlobs := 0
		seenCIDs := make(map[string]struct{})
		cursor := ""
		for range 50 {
			missing, err := atproto.RepoListMissingBlobs(ctx, targetClient, cursor, 500)
			if err != nil {
				break
			}
			for _, item := range missing.Blobs {
				if item == nil || item.Cid == "" {
					continue
				}
				if _, dup := seenCIDs[item.Cid]; dup {
					continue
				}
				seenCIDs[item.Cid] = struct{}{}
				blobBytes, getErr := atproto.SyncGetBlob(ctx, sourceClient, item.Cid, did)
				if getErr != nil {
					failedBlobs++
					continue
				}
				if _, upErr := atproto.RepoUploadBlob(ctx, targetClient, bytes.NewReader(blobBytes)); upErr != nil {
					failedBlobs++
					continue
				}
				transferredBlobs++
			}
			if missing.Cursor == nil || *missing.Cursor == "" {
				break
			}
			cursor = *missing.Cursor
		}

		if prefs, prefErr := bsky.ActorGetPreferences(ctx, sourceClient); prefErr == nil && prefs != nil {
			_ = bsky.ActorPutPreferences(ctx, targetClient, &bsky.ActorPutPreferences_Input{
				Preferences: prefs.Preferences,
			})
		}

		var recCreds struct {
			AlsoKnownAs         []string        `json:"alsoKnownAs,omitempty"`
			RotationKeys        []string        `json:"rotationKeys,omitempty"`
			Services            json.RawMessage `json:"services,omitempty"`
			VerificationMethods json.RawMessage `json:"verificationMethods,omitempty"`
		}
		if err := targetClient.Do(ctx, xrpc.Query, "", "com.atproto.identity.getRecommendedDidCredentials", nil, nil, &recCreds); err != nil {
			return fmt.Errorf("failed to get recommended DID credentials from target PDS: %w", err)
		}

		signReq := map[string]interface{}{
			"token": plcToken,
		}
		if len(recCreds.AlsoKnownAs) > 0 {
			signReq["alsoKnownAs"] = recCreds.AlsoKnownAs
		}
		if len(recCreds.RotationKeys) > 0 {
			signReq["rotationKeys"] = recCreds.RotationKeys
		}
		if len(recCreds.Services) > 0 {
			signReq["services"] = recCreds.Services
		}
		if len(recCreds.VerificationMethods) > 0 {
			signReq["verificationMethods"] = recCreds.VerificationMethods
		}

		var signOut struct {
			Operation json.RawMessage `json:"operation"`
		}
		if err := sourceClient.Do(ctx, xrpc.Procedure, "application/json", "com.atproto.identity.signPlcOperation", nil, signReq, &signOut); err != nil {
			return fmt.Errorf("failed to sign PLC operation on source PDS: %w", err)
		}

		submitReq := map[string]interface{}{
			"operation": signOut.Operation,
		}
		if err := targetClient.Do(ctx, xrpc.Procedure, "application/json", "com.atproto.identity.submitPlcOperation", nil, submitReq, nil); err != nil {
			return fmt.Errorf("failed to submit PLC operation to target PDS: %w", err)
		}

		if err := atproto.ServerActivateAccount(ctx, targetClient); err != nil {
			return fmt.Errorf("failed to activate migrated account on target PDS: %w", err)
		}

		sourceDeactivated := false
		if input.DeactivateSource {
			if deactErr := atproto.ServerDeactivateAccount(ctx, sourceClient, &atproto.ServerDeactivateAccount_Input{}); deactErr == nil {
				sourceDeactivated = true
			}
		}

		result = &PDSMigrationResultDTO{
			TargetPDS:         targetHost,
			DID:               migratedDID,
			Handle:            migratedHandle,
			ImportedRepoBytes: len(carBytes),
			TransferredBlobs:  transferredBlobs,
			FailedBlobs:       failedBlobs,
			PLCSubmitted:      true,
			TargetActivated:   true,
			SourceDeactivated: sourceDeactivated,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if newTargetClient != nil && result != nil {
		CachePDSHost(migratedDID, targetHost)
		s.clientMgr.SetClient(newTargetClient)
		if s.clientMgr.db != nil {
			_ = s.clientMgr.db.SaveSession(migratedDID, migratedHandle, newAccessJwt, newRefreshJwt, targetHost)
		}
	}

	return result, nil
}

