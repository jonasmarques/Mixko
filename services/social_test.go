package services

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/bluesky-social/indigo/api/atproto"
	"github.com/bluesky-social/indigo/api/bsky"
)

func isMutedWordsPref(p bsky.ActorDefs_Preferences_Elem) bool {
	return p.ActorDefs_MutedWordsPref != nil
}

func buildMutedWordsPref(words ...string) func() bsky.ActorDefs_Preferences_Elem {
	return func() bsky.ActorDefs_Preferences_Elem {
		return bsky.ActorDefs_Preferences_Elem{
			ActorDefs_MutedWordsPref: &bsky.ActorDefs_MutedWordsPref{Items: buildMutedWords(words)},
		}
	}
}

func TestReplacePrefAppendsWhenAbsent(t *testing.T) {
	adult := bsky.ActorDefs_Preferences_Elem{
		ActorDefs_AdultContentPref: &bsky.ActorDefs_AdultContentPref{Enabled: true},
	}

	got := replacePref([]bsky.ActorDefs_Preferences_Elem{adult}, isMutedWordsPref, buildMutedWordsPref("spoiler"))

	if len(got) != 2 {
		t.Fatalf("got %d preferences, want 2", len(got))
	}
	if got[0].ActorDefs_AdultContentPref == nil {
		t.Error("the unrelated preference was dropped")
	}
	if got[1].ActorDefs_MutedWordsPref == nil {
		t.Error("the new preference was not appended")
	}
}

func TestReplacePrefReplacesInPlace(t *testing.T) {
	prefs := []bsky.ActorDefs_Preferences_Elem{
		{ActorDefs_AdultContentPref: &bsky.ActorDefs_AdultContentPref{Enabled: true}},
		{ActorDefs_MutedWordsPref: &bsky.ActorDefs_MutedWordsPref{Items: buildMutedWords([]string{"old"})}},
		{ActorDefs_ThreadViewPref: &bsky.ActorDefs_ThreadViewPref{}},
	}

	got := replacePref(prefs, isMutedWordsPref, buildMutedWordsPref("new"))

	if len(got) != 3 {
		t.Fatalf("got %d preferences, want 3 (order and count preserved)", len(got))
	}
	// Position matters: unrelated preferences must not be reordered.
	if got[0].ActorDefs_AdultContentPref == nil || got[2].ActorDefs_ThreadViewPref == nil {
		t.Fatal("unrelated preferences were reordered or dropped")
	}

	items := got[1].ActorDefs_MutedWordsPref.Items
	if len(items) != 1 || items[0].Value != "new" {
		t.Errorf("muted words = %+v, want a single entry \"new\"", items)
	}
}

// A malformed account can end up with two muted-word prefs; keeping both would
// make the stale one win at random.
func TestReplacePrefCollapsesDuplicates(t *testing.T) {
	prefs := []bsky.ActorDefs_Preferences_Elem{
		{ActorDefs_MutedWordsPref: &bsky.ActorDefs_MutedWordsPref{Items: buildMutedWords([]string{"a"})}},
		{ActorDefs_MutedWordsPref: &bsky.ActorDefs_MutedWordsPref{Items: buildMutedWords([]string{"b"})}},
	}

	got := replacePref(prefs, isMutedWordsPref, buildMutedWordsPref("c"))

	if len(got) != 1 {
		t.Fatalf("got %d preferences, want 1", len(got))
	}
	if got[0].ActorDefs_MutedWordsPref.Items[0].Value != "c" {
		t.Error("the surviving preference is not the new one")
	}
}

func TestBuildMutedWordsTargets(t *testing.T) {
	items := buildMutedWords([]string{"spoiler", "leak"})

	if len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}
	for _, item := range items {
		if len(item.Targets) != 2 {
			t.Fatalf("word %q has %d targets, want content and tag", item.Value, len(item.Targets))
		}
		if *item.Targets[0] != "content" || *item.Targets[1] != "tag" {
			t.Errorf("word %q targets = %q/%q", item.Value, *item.Targets[0], *item.Targets[1])
		}
	}
}

func TestBuildMutedWordsEmptyIsNotNil(t *testing.T) {
	// A nil slice would serialise as JSON null and the server rejects it.
	if items := buildMutedWords(nil); items == nil {
		t.Error("buildMutedWords(nil) returned nil, want an empty slice")
	}
}

func TestBuildContentLabelPrefsMapsShowToIgnore(t *testing.T) {
	prefs := buildContentLabelPrefs([]ContentFilterDTO{
		{Label: "nudity", Visibility: "show"},
		{Label: "gore", Visibility: "hide", LabelerDid: "did:plc:abc"},
	})

	if len(prefs) != 2 {
		t.Fatalf("got %d preferences, want 2", len(prefs))
	}

	first := prefs[0].ActorDefs_ContentLabelPref
	if first.Visibility != "ignore" {
		t.Errorf("visibility = %q, want the lexicon's \"ignore\"", first.Visibility)
	}
	if first.LabelerDid != nil {
		t.Error("an empty labeler DID should stay unset, not become an empty string")
	}

	second := prefs[1].ActorDefs_ContentLabelPref
	if second.Visibility != "hide" {
		t.Errorf("visibility = %q, want \"hide\" passed through", second.Visibility)
	}
	if second.LabelerDid == nil || *second.LabelerDid != "did:plc:abc" {
		t.Error("labeler DID was not carried over")
	}
}

func TestSanitizePronouns(t *testing.T) {
	if got := sanitizePronouns("  ele/dele\n "); got != "ele/dele" {
		t.Errorf("sanitizePronouns trimmed = %q, want %q", got, "ele/dele")
	}
	if got := sanitizePronouns("   "); got != "" {
		t.Errorf("sanitizePronouns blank = %q, want empty", got)
	}
	longInput := "abcdefghijklmnopqrstuvwxyz"
	if got := sanitizePronouns(longInput); len([]rune(got)) != 20 {
		t.Errorf("sanitizePronouns length = %d runes (%q), want 20", len([]rune(got)), got)
	}
}

func TestParseProfileViewsCarryPronouns(t *testing.T) {
	pronouns := " ela/dela "
	pv := ParseProfileView(&bsky.ActorDefs_ProfileView{
		Did:      "did:plc:test1",
		Handle:   "alice.bsky.social",
		Pronouns: &pronouns,
	})
	if pv == nil || pv.Pronouns != "ela/dela" {
		t.Fatalf("ParseProfileView Pronouns = %v, want %q", pv, "ela/dela")
	}

	pvb := ParseProfileViewBasic(&bsky.ActorDefs_ProfileViewBasic{
		Did:      "did:plc:test2",
		Handle:   "bob.bsky.social",
		Pronouns: &pronouns,
	})
	if pvb == nil || pvb.Pronouns != "ela/dela" {
		t.Fatalf("ParseProfileViewBasic Pronouns = %v, want %q", pvb, "ela/dela")
	}
}

func TestParseVerificationStateAndIdentityLabels(t *testing.T) {
	issuerName := "Bluesky"
	issuerHandle := "bsky.app"
	verified, trusted, verifiedBy := parseVerificationState(&bsky.ActorDefs_VerificationState{
		VerifiedStatus:        "valid",
		TrustedVerifierStatus: "none",
		Verifications: []*bsky.ActorDefs_VerificationView{
			{
				IsValid:           true,
				Issuer:            "did:plc:bsky",
				IssuerDisplayName: &issuerName,
				IssuerHandle:      &issuerHandle,
			},
		},
	})
	if !verified || trusted {
		t.Errorf("verified=%v trusted=%v, want true/false", verified, trusted)
	}
	if len(verifiedBy) != 1 || verifiedBy[0] != "Bluesky (@bsky.app)" {
		t.Errorf("verifiedBy = %v, want [Bluesky (@bsky.app)]", verifiedBy)
	}

	isBot, hideLoggedOut := parseProfileIdentityLabels([]*atproto.LabelDefs_Label{
		{Val: "bot"},
		{Val: "!no-unauthenticated"},
	})
	if !isBot || !hideLoggedOut {
		t.Errorf("isBot=%v hideLoggedOut=%v, want true/true", isBot, hideLoggedOut)
	}
}

func TestBuildGermMessageMeURL(t *testing.T) {
	gotEveryone := buildGermMessageMeURL("https://germ.network/dm", "everyone", "did:plc:viewer", "did:plc:target", false)
	if gotEveryone != "https://germ.network/dm#did:plc:target+did:plc:viewer" {
		t.Errorf("everyone URL = %q", gotEveryone)
	}
	gotNone := buildGermMessageMeURL("https://germ.network/dm", "none", "did:plc:viewer", "did:plc:target", true)
	if gotNone != "" {
		t.Errorf("none URL = %q, want empty", gotNone)
	}
	gotNotFollowed := buildGermMessageMeURL("https://germ.network/dm", "usersIFollow", "did:plc:viewer", "did:plc:target", false)
	if gotNotFollowed != "" {
		t.Errorf("usersIFollow (not followed) = %q, want empty", gotNotFollowed)
	}
	gotFollowed := buildGermMessageMeURL("https://germ.network/dm", "usersIFollow", "did:plc:viewer", "did:plc:target", true)
	if gotFollowed != "https://germ.network/dm#did:plc:target+did:plc:viewer" {
		t.Errorf("usersIFollow (followed) = %q", gotFollowed)
	}
}

func TestUpdateGermDeclarationPreservesExistingKeys(t *testing.T) {
	var written map[string]interface{}
	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.getRecord":
			w.Write([]byte(`{
				"uri":"at://did:plc:me/com.germnetwork.declaration/self",
				"cid":"cid-germ",
				"value":{
					"$type":"com.germnetwork.declaration",
					"version":"1.0.0",
					"currentKey":{"$bytes":"AQEBAQEBAQ"},
					"keyPackage":{"$bytes":"AgICAg"},
					"messageMe":{"showButtonTo":"everyone","messageMeUrl":"https://germ.network/old"}
				}
			}`))
		case "/xrpc/com.atproto.repo.putRecord":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &written)
			w.Write([]byte(`{"uri":"at://did:plc:me/com.germnetwork.declaration/self","cid":"cid-germ2"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	svc := NewSocialService(mgr)
	decl, err := svc.GetGermDeclaration()
	if err != nil {
		t.Fatalf("GetGermDeclaration: %v", err)
	}
	if !decl.Exists || decl.ShowButtonTo != "everyone" || decl.MessageMeURL != "https://germ.network/old" {
		t.Fatalf("unexpected decl: %+v", decl)
	}

	if err := svc.UpdateGermDeclaration("usersIFollow", "https://germ.network/new#ignored"); err != nil {
		t.Fatalf("UpdateGermDeclaration: %v", err)
	}
	rec, _ := written["record"].(map[string]interface{})
	if rec["keyPackage"] == nil || rec["currentKey"] == nil {
		t.Fatalf("existing cryptographic keys were not preserved: %+v", rec)
	}
	mm, _ := rec["messageMe"].(map[string]interface{})
	if mm["showButtonTo"] != "usersIFollow" || mm["messageMeUrl"] != "https://germ.network/new" {
		t.Fatalf("unexpected messageMe: %+v", mm)
	}
}

func TestPersonalDetailsLiveEventPrefsAndStage2Endpoints(t *testing.T) {
	var savedPrefs []map[string]interface{}
	var dismissedDid string
	var createdVerifCollection string

	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/app.bsky.actor.getPreferences":
			w.Write([]byte(`{"preferences":[
				{"$type":"app.bsky.actor.defs#personalDetailsPref","birthDate":"1995-05-10T00:00:00.000Z"},
				{"$type":"app.bsky.actor.defs#declaredAgePref","isOverAge13":true,"isOverAge16":true,"isOverAge18":true},
				{"$type":"app.bsky.actor.defs#liveEventPreferences","hideAllFeeds":true,"hiddenFeedIds":["feed1"]}
			]}`))
		case "/xrpc/app.bsky.actor.putPreferences":
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Preferences []map[string]interface{} `json:"preferences"`
			}
			_ = json.Unmarshal(body, &payload)
			savedPrefs = payload.Preferences
			w.Write([]byte(`{}`))
		case "/xrpc/app.bsky.contact.dismissMatch":
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Subject string `json:"subject"`
			}
			_ = json.Unmarshal(body, &payload)
			dismissedDid = payload.Subject
			w.Write([]byte(`{}`))
		case "/xrpc/app.bsky.contact.getSyncStatus":
			w.Write([]byte(`{"syncStatus":{"syncedAt":"2026-12-09T09:00:00Z","matchesCount":3}}`))
		case "/xrpc/app.bsky.ageassurance.getConfig":
			w.Write([]byte(`{"regions":[{"countryCode":"BR","minAccessAge":18,"rules":[]}]}`))
		case "/xrpc/com.atproto.repo.createRecord":
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Collection string `json:"collection"`
			}
			_ = json.Unmarshal(body, &payload)
			createdVerifCollection = payload.Collection
			w.Write([]byte(`{"uri":"at://did:plc:me/app.bsky.graph.verification/v1","cid":"cid-v1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	svc := NewSocialService(mgr)
	prefs, err := svc.GetPreferences()
	if err != nil {
		t.Fatalf("GetPreferences: %v", err)
	}
	if prefs.BirthDate != "1995-05-10T00:00:00.000Z" || prefs.DeclaredAgeOver18 == nil || !*prefs.DeclaredAgeOver18 || !prefs.LiveEventHideAllFeeds {
		t.Fatalf("unexpected prefs: %+v", prefs)
	}

	if err := svc.UpdatePersonalDetails("1992-03-15"); err != nil {
		t.Fatalf("UpdatePersonalDetails: %v", err)
	}
	if len(savedPrefs) == 0 {
		t.Fatalf("expected preferences to be saved")
	}

	if err := svc.UpdateLiveEventPreferences(false, []string{"feed2"}); err != nil {
		t.Fatalf("UpdateLiveEventPreferences: %v", err)
	}

	if err := svc.DismissContactMatch("did:plc:match1"); err != nil {
		t.Fatalf("DismissContactMatch: %v", err)
	}
	if dismissedDid != "did:plc:match1" {
		t.Fatalf("dismissedDid = %q, want did:plc:match1", dismissedDid)
	}

	syncSt, err := svc.GetContactSyncStatus()
	if err != nil || !syncSt.Synced || syncSt.MatchesCount != 3 {
		t.Fatalf("unexpected syncStatus: %+v, err=%v", syncSt, err)
	}

	aaCfg, err := svc.GetAgeAssuranceConfig()
	if err != nil || len(aaCfg.Regions) != 1 || aaCfg.Regions[0].CountryCode != "BR" {
		t.Fatalf("unexpected age assurance config: %+v, err=%v", aaCfg, err)
	}

	verURI, err := svc.VerifyAccount("did:plc:alice", "alice.bsky.social", "Alice")
	if err != nil || verURI == "" || createdVerifCollection != "app.bsky.graph.verification" {
		t.Fatalf("VerifyAccount failed: uri=%q col=%q err=%v", verURI, createdVerifCollection, err)
	}
}
