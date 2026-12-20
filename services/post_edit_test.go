package services

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGetEditablePostExpandsShortenedLinksAndExtractsFields(t *testing.T) {
	const uri = "at://did:plc:me/app.bsky.feed.post/3ledit1"
	const cid = "bafyreioriginalcid1"

	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.getRecord":
			fmt.Fprint(w, `{
				"uri":"`+uri+`",
				"cid":"`+cid+`",
				"value":{
					"$type":"app.bsky.feed.post",
					"text":"Confira example.com/artigo/muito... e clique aqui",
					"createdAt":"2026-12-20T12:00:00.000Z",
					"langs":["pt","en"],
					"facets":[
						{
							"index":{"byteStart":8,"byteEnd":35},
							"features":[{"$type":"app.bsky.richtext.facet#link","uri":"https://example.com/artigo/muito-longo"}]
						},
						{
							"index":{"byteStart":38,"byteEnd":49},
							"features":[{"$type":"app.bsky.richtext.facet#link","uri":"https://other.test/page"}]
						}
					],
					"embed":{
						"$type":"app.bsky.embed.images",
						"images":[
							{"alt":"Gato dormindo","image":{"$type":"blob","ref":{"$link":"bafkreiimg1"},"mimeType":"image/jpeg","size":12345},"aspectRatio":{"width":800,"height":600}}
						]
					},
					"labels":{
						"$type":"com.atproto.label.defs#selfLabels",
						"values":[{"val":"nudity"},{"val":"custom-future-label"}]
					}
				}
			}`)
		case "/xrpc/app.bsky.feed.getPosts":
			fmt.Fprint(w, `{
				"posts":[{
					"uri":"`+uri+`",
					"cid":"`+cid+`",
					"author":{"did":"did:plc:me","handle":"me.bsky.social"},
					"record":{"$type":"app.bsky.feed.post","text":"Confira example.com/artigo/muito... e clique aqui","createdAt":"2026-12-20T12:00:00.000Z"},
					"embed":{
						"$type":"app.bsky.embed.images#view",
						"images":[{"thumb":"https://cdn.bsky.app/thumb1.jpg","fullsize":"https://cdn.bsky.app/full1.jpg","alt":"Gato dormindo","aspectRatio":{"width":800,"height":600}}]
					},
					"indexedAt":"2026-12-20T12:00:01.000Z"
				}]
			}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	svc := NewPostBuilderService(mgr)
	got, err := svc.GetEditablePost(uri)
	if err != nil {
		t.Fatalf("GetEditablePost: %v", err)
	}

	wantText := "Confira https://example.com/artigo/muito-longo e clique aqui"
	if got.Text != wantText {
		t.Errorf("Text = %q, want %q", got.Text, wantText)
	}
	if got.CID != cid {
		t.Errorf("CID = %q, want %q", got.CID, cid)
	}
	if got.IndexedAt != "2026-12-20T12:00:01.000Z" {
		t.Errorf("IndexedAt = %q, want AppView indexedAt", got.IndexedAt)
	}
	if len(got.Langs) != 2 || got.Langs[0] != "pt" || got.Langs[1] != "en" {
		t.Errorf("Langs = %v, want [pt en]", got.Langs)
	}
	if len(got.Images) != 1 || got.Images[0].Alt != "Gato dormindo" || got.Images[0].Thumb != "https://cdn.bsky.app/thumb1.jpg" {
		t.Errorf("Images = %+v", got.Images)
	}
	if !got.CanAddSelfLabels {
		t.Errorf("CanAddSelfLabels = false, want true")
	}
	if len(got.SelfLabels) != 1 || got.SelfLabels[0] != "nudity" {
		t.Errorf("SelfLabels = %v, want [nudity]", got.SelfLabels)
	}
	if !got.HasEmbed {
		t.Errorf("HasEmbed = false, want true")
	}
}

func TestGetEditablePostRejectsAlreadyEditedAndOtherAuthor(t *testing.T) {
	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.getRecord":
			fmt.Fprint(w, `{"uri":"at://did:plc:me/app.bsky.feed.post/edited1","cid":"cid-edited","value":{"$type":"app.bsky.feed.post","text":"Already edited","createdAt":"2026-12-20T12:00:00.000Z"}}`)
		case "/xrpc/app.bsky.feed.getPosts":
			fmt.Fprint(w, `{"posts":[{"uri":"at://did:plc:me/app.bsky.feed.post/edited1","cid":"cid-edited","author":{"did":"did:plc:me","handle":"me.bsky.social"},"record":{"$type":"app.bsky.feed.post","text":"Already edited","createdAt":"2026-12-20T12:00:00.000Z"},"indexedAt":"2026-12-20T12:00:00.000Z","editedAt":"2026-12-20T12:01:00.000Z"}]}`)
		}
	})

	svc := NewPostBuilderService(mgr)
	if _, err := svc.GetEditablePost("at://did:plc:someoneelse/app.bsky.feed.post/abc"); err == nil || !strings.Contains(err.Error(), ErrCodeEditNotAuthor) {
		t.Fatalf("expected %s for other author, got %v", ErrCodeEditNotAuthor, err)
	}
	if _, err := svc.GetEditablePost("at://did:plc:me/app.bsky.feed.post/edited1"); err == nil || !strings.Contains(err.Error(), ErrCodeEditAlreadyEdited) {
		t.Fatalf("expected %s for already edited post, got %v", ErrCodeEditAlreadyEdited, err)
	}
}

func TestEditPostPreservesUntouchedAndUnknownFieldsAndConfirmsOnAppView(t *testing.T) {
	const uri = "at://did:plc:me/app.bsky.feed.post/3ledit2"
	const oldCID = "bafyreioldcid"
	const newCID = "bafyreinewcid"
	const editedAt = "2026-12-20T12:02:10.000Z"

	var capturedPut map[string]interface{}
	pollCalls := 0

	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.getRecord":
			fmt.Fprint(w, `{
				"uri":"`+uri+`",
				"cid":"`+oldCID+`",
				"value":{
					"$type":"app.bsky.feed.post",
					"text":"Texto com ero #mixko",
					"createdAt":"2026-12-20T12:00:00.000Z",
					"langs":["pt"],
					"futureUnknownField":{"nested":42},
					"reply":{
						"root":{"uri":"at://did:plc:root/app.bsky.feed.post/1","cid":"root-cid"},
						"parent":{"uri":"at://did:plc:parent/app.bsky.feed.post/2","cid":"parent-cid"}
					},
					"embed":{
						"$type":"app.bsky.embed.recordWithMedia",
						"record":{"$type":"app.bsky.embed.record","record":{"uri":"at://did:plc:q/app.bsky.feed.post/q1","cid":"q-cid"}},
						"media":{
							"$type":"app.bsky.embed.images",
							"images":[
								{"alt":"Antigo alt","image":{"$type":"blob","ref":{"$link":"bafkreiabc"},"mimeType":"image/jpeg","size":98765},"aspectRatio":{"width":1200,"height":900}}
							]
						}
					},
					"labels":{
						"$type":"com.atproto.label.defs#selfLabels",
						"values":[{"val":"nudity"},{"val":"keep-unknown-label"}]
					}
				}
			}`)
		case "/xrpc/com.atproto.repo.putRecord":
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &capturedPut); err != nil {
				t.Fatalf("unmarshal putRecord body: %v", err)
			}
			fmt.Fprintf(w, `{"uri":%q,"cid":%q}`, uri, newCID)
		case "/xrpc/app.bsky.feed.getPosts":
			pollCalls++
			if pollCalls == 1 {
				fmt.Fprintf(w, `{"posts":[{"uri":%q,"cid":%q,"author":{"did":"did:plc:me","handle":"me.bsky.social"},"record":{"$type":"app.bsky.feed.post","text":"Texto com ero #mixko","createdAt":"2026-12-20T12:00:00.000Z"},"indexedAt":"2026-12-20T12:00:00.000Z"}]}`, uri, oldCID)
				return
			}
			fmt.Fprintf(w, `{"posts":[{"uri":%q,"cid":%q,"author":{"did":"did:plc:me","handle":"me.bsky.social"},"record":{"$type":"app.bsky.feed.post","text":"Texto corrigido #mixko","createdAt":"2026-12-20T12:00:00.000Z"},"indexedAt":"2026-12-20T12:00:00.000Z","editedAt":%q}]}`, uri, newCID, editedAt)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	svc := NewPostBuilderService(mgr)
	svc.editPollInterval = 1 * time.Millisecond

	res, err := svc.EditPost(&EditPostInputDTO{
		URI:             uri,
		OriginalCID:     oldCID,
		Text:            "Texto corrigido #mixko",
		TextChanged:     true,
		Langs:           []string{"en"},
		ImageAlts:       []string{"Novo alt descritivo"},
		AddedSelfLabels: []string{"graphic-media"},
	})
	if err != nil {
		t.Fatalf("EditPost: %v", err)
	}
	if pollCalls != 2 {
		t.Errorf("pollCalls = %d, want 2", pollCalls)
	}
	if res.CID != newCID || res.EditedAt != editedAt || res.Text != "Texto corrigido #mixko" {
		t.Errorf("unexpected result: %+v", res)
	}
	if len(res.Langs) != 1 || res.Langs[0] != "en" {
		t.Errorf("res.Langs = %v, want [en]", res.Langs)
	}
	if len(res.ImageAlts) != 1 || res.ImageAlts[0] != "Novo alt descritivo" {
		t.Errorf("res.ImageAlts = %v", res.ImageAlts)
	}
	if len(res.Labels) != 3 {
		t.Errorf("res.Labels = %v, want 3 labels (existing + unknown + added)", res.Labels)
	}

	if capturedPut["swapRecord"] != oldCID {
		t.Errorf("swapRecord = %v, want %q", capturedPut["swapRecord"], oldCID)
	}
	rec, _ := capturedPut["record"].(map[string]interface{})
	if rec["createdAt"] != "2026-12-20T12:00:00.000Z" {
		t.Errorf("createdAt changed: %v", rec["createdAt"])
	}
	if rec["futureUnknownField"] == nil {
		t.Errorf("unknown field was dropped from record")
	}
	if rec["reply"] == nil {
		t.Errorf("reply ref was dropped from record")
	}
	facets, _ := rec["facets"].([]interface{})
	if len(facets) != 1 {
		t.Fatalf("expected 1 hashtag facet, got %v", rec["facets"])
	}
	embedMap, _ := rec["embed"].(map[string]interface{})
	mediaMap, _ := embedMap["media"].(map[string]interface{})
	imgs, _ := mediaMap["images"].([]interface{})
	img0, _ := imgs[0].(map[string]interface{})
	if img0["alt"] != "Novo alt descritivo" {
		t.Errorf("image alt = %v, want Novo alt descritivo", img0["alt"])
	}
	blobMap, _ := img0["image"].(map[string]interface{})
	if blobMap["size"] != float64(98765) {
		t.Errorf("blob size corrupted: %v", blobMap["size"])
	}
}

func TestEditPostKeepsOriginalFacetsWhenTextUnchanged(t *testing.T) {
	const uri = "at://did:plc:me/app.bsky.feed.post/3ledit3"
	const oldCID = "cid-keep-facets"
	const newCID = "cid-alt-only"

	var capturedPut map[string]interface{}
	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/com.atproto.repo.getRecord":
			fmt.Fprint(w, `{
				"uri":"`+uri+`",
				"cid":"`+oldCID+`",
				"value":{
					"$type":"app.bsky.feed.post",
					"text":"custom anchor",
					"createdAt":"2026-12-20T12:00:00.000Z",
					"facets":[{"index":{"byteStart":0,"byteEnd":13},"features":[{"$type":"app.bsky.richtext.facet#link","uri":"https://example.org/special"}]}],
					"embed":{
						"$type":"app.bsky.embed.gallery",
						"items":[
							{"$type":"app.bsky.embed.gallery#image","alt":"before","image":{"$type":"blob","ref":{"$link":"baf1"},"mimeType":"image/jpeg","size":10}},
							{"$type":"app.bsky.embed.gallery#unknownItem","other":"keep"}
						]
					}
				}
			}`)
		case "/xrpc/com.atproto.repo.putRecord":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &capturedPut)
			fmt.Fprintf(w, `{"uri":%q,"cid":%q}`, uri, newCID)
		case "/xrpc/app.bsky.feed.getPosts":
			fmt.Fprintf(w, `{"posts":[{"uri":%q,"cid":%q,"author":{"did":"did:plc:me","handle":"me.bsky.social"},"record":{"$type":"app.bsky.feed.post","text":"custom anchor","createdAt":"2026-12-20T12:00:00.000Z"},"indexedAt":"2026-12-20T12:00:00.000Z","editedAt":"2026-12-20T12:01:00.000Z"}]}`, uri, newCID)
		}
	})

	svc := NewPostBuilderService(mgr)
	svc.editPollInterval = 1 * time.Millisecond

	res, err := svc.EditPost(&EditPostInputDTO{
		URI:         uri,
		OriginalCID: oldCID,
		Text:        "custom anchor",
		TextChanged: false,
		ImageAlts:   []string{"after"},
	})
	if err != nil {
		t.Fatalf("EditPost: %v", err)
	}
	if res.CID != newCID {
		t.Errorf("CID = %q, want %q", res.CID, newCID)
	}
	rec, _ := capturedPut["record"].(map[string]interface{})
	facets, _ := rec["facets"].([]interface{})
	if len(facets) != 1 {
		t.Fatalf("expected original facet to be preserved, got %v", rec["facets"])
	}
	embedMap, _ := rec["embed"].(map[string]interface{})
	items, _ := embedMap["items"].([]interface{})
	item0, _ := items[0].(map[string]interface{})
	item1, _ := items[1].(map[string]interface{})
	if item0["alt"] != "after" {
		t.Errorf("gallery item 0 alt = %v, want after", item0["alt"])
	}
	if item1["other"] != "keep" {
		t.Errorf("gallery item 1 modified: %v", item1)
	}
}

func TestEditPostHandlesSwapConflictAndUnconfirmedAppView(t *testing.T) {
	t.Run("InvalidSwap returns PostChanged", func(t *testing.T) {
		const uri = "at://did:plc:me/app.bsky.feed.post/swap1"
		mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/xrpc/com.atproto.repo.getRecord":
				fmt.Fprint(w, `{"uri":"`+uri+`","cid":"cid-1","value":{"$type":"app.bsky.feed.post","text":"old","createdAt":"2026-12-20T12:00:00.000Z"}}`)
			case "/xrpc/com.atproto.repo.putRecord":
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":"InvalidSwap","message":"Record was at different cid"}`)
			}
		})
		svc := NewPostBuilderService(mgr)
		_, err := svc.EditPost(&EditPostInputDTO{
			URI:         uri,
			OriginalCID: "cid-1",
			Text:        "new",
			TextChanged: true,
		})
		if err == nil || !strings.Contains(err.Error(), ErrCodeEditPostChanged) {
			t.Fatalf("expected %s, got %v", ErrCodeEditPostChanged, err)
		}
	})

	t.Run("AppView timeout returns EditNotConfirmed", func(t *testing.T) {
		const uri = "at://did:plc:me/app.bsky.feed.post/unconf1"
		mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/xrpc/com.atproto.repo.getRecord":
				fmt.Fprint(w, `{"uri":"`+uri+`","cid":"cid-old","value":{"$type":"app.bsky.feed.post","text":"old","createdAt":"2026-12-20T12:00:00.000Z"}}`)
			case "/xrpc/com.atproto.repo.putRecord":
				fmt.Fprint(w, `{"uri":"`+uri+`","cid":"cid-new"}`)
			case "/xrpc/app.bsky.feed.getPosts":
				fmt.Fprint(w, `{"posts":[{"uri":"`+uri+`","cid":"cid-old","author":{"did":"did:plc:me","handle":"me.bsky.social"},"record":{"$type":"app.bsky.feed.post","text":"old","createdAt":"2026-12-20T12:00:00.000Z"},"indexedAt":"2026-12-20T12:00:00.000Z"}]}`)
			}
		})
		svc := NewPostBuilderService(mgr)
		svc.editPollInterval = 1 * time.Millisecond
		svc.editMaxAttempts = 2
		_, err := svc.EditPost(&EditPostInputDTO{
			URI:         uri,
			OriginalCID: "cid-old",
			Text:        "new",
			TextChanged: true,
		})
		if err == nil || !strings.Contains(err.Error(), ErrCodeEditNotConfirmed) {
			t.Fatalf("expected %s, got %v", ErrCodeEditNotConfirmed, err)
		}
	})
}

func TestGetPostVersionsAndTimelineSniffsEditedAt(t *testing.T) {
	const uri = "at://did:plc:me/app.bsky.feed.post/3lhist1"
	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/app.bsky.feed.getTimeline":
			fmt.Fprint(w, `{
				"feed":[{
					"post":{
						"uri":"`+uri+`",
						"cid":"cid-v2",
						"author":{"did":"did:plc:me","handle":"me.bsky.social","displayName":"Me"},
						"record":{"$type":"app.bsky.feed.post","text":"Versao editada","langs":["pt"],"createdAt":"2026-12-20T12:00:00.000Z"},
						"indexedAt":"2026-12-20T12:00:00.000Z",
						"editedAt":"2026-12-20T12:02:00.000Z"
					}
				}]
			}`)
		case "/xrpc/app.bsky.feed.getPostVersions":
			fmt.Fprint(w, `{
				"uri":"`+uri+`",
				"versions":[
					{
						"uri":"`+uri+`",
						"cid":"cid-v2",
						"author":{"did":"did:plc:me","handle":"me.bsky.social","displayName":"Me"},
						"record":{"$type":"app.bsky.feed.post","text":"Versao editada","langs":["pt"],"createdAt":"2026-12-20T12:00:00.000Z"},
						"indexedAt":"2026-12-20T12:00:00.000Z",
						"editedAt":"2026-12-20T12:02:00.000Z"
					},
					{
						"uri":"`+uri+`",
						"cid":"cid-v1",
						"author":{"did":"did:plc:me","handle":"me.bsky.social","displayName":"Me"},
						"record":{"$type":"app.bsky.feed.post","text":"Versao original","langs":["en"],"createdAt":"2026-12-20T12:00:00.000Z"},
						"indexedAt":"2026-12-20T12:00:00.000Z"
					}
				]
			}`)
		}
	})

	feedSvc := NewFeedService(mgr)
	tl, err := feedSvc.GetTimeline("", 10)
	if err != nil {
		t.Fatalf("GetTimeline: %v", err)
	}
	if len(tl.Posts) != 1 || tl.Posts[0].EditedAt != "2026-12-20T12:02:00.000Z" {
		t.Fatalf("expected timeline post to carry sniffed editedAt, got %+v", tl.Posts)
	}

	hist, err := feedSvc.GetPostVersions(uri)
	if err != nil {
		t.Fatalf("GetPostVersions: %v", err)
	}
	if len(hist.Versions) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(hist.Versions))
	}
	if hist.Versions[0].EditedAt != "2026-12-20T12:02:00.000Z" || hist.Versions[0].Text != "Versao editada" {
		t.Errorf("unexpected version 0: %+v", hist.Versions[0])
	}
	if hist.Versions[1].EditedAt != "" || hist.Versions[1].Text != "Versao original" {
		t.Errorf("unexpected version 1: %+v", hist.Versions[1])
	}
}
