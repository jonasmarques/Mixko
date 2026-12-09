package services

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestChatReplyToDeletedAndBeforeJoinAndJoinLinkEmbed(t *testing.T) {
	var sentEmbedType string
	var sentCode string
	var markedReadConvo string
	var batchCount int
	var deletedAccount bool

	mgr := stubClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/xrpc/chat.bsky.convo.getConvo":
			w.Write([]byte(`{"convo":{"id":"c1","rev":"1","members":[],"muted":false,"unreadCount":0}}`))
		case "/xrpc/chat.bsky.convo.getMessages":
			w.Write([]byte(`{
				"messages":[
					{
						"$type":"chat.bsky.convo.defs#messageView",
						"id":"m1","rev":"1","text":"reply to deleted","sentAt":"2026-12-09T10:00:00Z",
						"sender":{"did":"did:plc:other"},
						"replyTo":{"$type":"chat.bsky.convo.defs#deletedMessageView","id":"m0","rev":"0","sender":{"did":"did:plc:other"},"sentAt":"2026-12-09T09:00:00Z"}
					},
					{
						"$type":"chat.bsky.convo.defs#messageView",
						"id":"m2","rev":"2","text":"reply before join","sentAt":"2026-12-09T10:01:00Z",
						"sender":{"did":"did:plc:other"},
						"replyTo":{"$type":"chat.bsky.convo.defs#messageBeforeUserJoinedGroupView","id":"m_old","rev":"0","sender":{"did":"did:plc:other"},"sentAt":"2026-12-09T08:00:00Z"}
					}
				]
			}`))
		case "/xrpc/chat.bsky.convo.sendMessage":
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Message struct {
					Embed struct {
						Type string `json:"$type"`
						Code string `json:"code"`
					} `json:"embed"`
				} `json:"message"`
			}
			_ = json.Unmarshal(body, &payload)
			sentEmbedType = payload.Message.Embed.Type
			sentCode = payload.Message.Embed.Code
			w.Write([]byte(`{"id":"m3"}`))
		case "/xrpc/chat.bsky.group.updateJoinRequestsRead":
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				ConvoId string `json:"convoId"`
			}
			_ = json.Unmarshal(body, &payload)
			markedReadConvo = payload.ConvoId
			w.Write([]byte(`{}`))
		case "/xrpc/chat.bsky.convo.getConvoMembers":
			w.Write([]byte(`{"cursor":"next","members":[{"did":"did:plc:u1","handle":"u1.bsky.social","displayName":"User 1"}]}`))
		case "/xrpc/chat.bsky.convo.sendMessageBatch":
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Items []json.RawMessage `json:"items"`
			}
			_ = json.Unmarshal(body, &payload)
			batchCount = len(payload.Items)
			w.Write([]byte(`{"items":[]}`))
		case "/xrpc/chat.bsky.actor.deleteAccount":
			deletedAccount = true
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	origHost := chatServiceHost
	chatServiceHost = mgr.client.Host
	t.Cleanup(func() { chatServiceHost = origHost })

	svc := NewChatService(mgr)
	msgs, err := svc.GetMessages("c1", "")
	if err != nil {
		t.Fatalf("GetMessages: %v", err)
	}
	if len(msgs.Messages) != 2 || !msgs.Messages[0].ReplyToDeleted || !msgs.Messages[1].ReplyToBeforeJoin {
		t.Fatalf("unexpected reply flags: %+v", msgs.Messages)
	}

	if err := svc.SendMessageWithJoinLink("c1", "Join us!", "https://bsky.app/join/ABC123"); err != nil {
		t.Fatalf("SendMessageWithJoinLink: %v", err)
	}
	if sentEmbedType != "chat.bsky.embed.joinLink" || sentCode != "ABC123" {
		t.Fatalf("unexpected joinLink embed: type=%q code=%q", sentEmbedType, sentCode)
	}

	if err := svc.MarkGroupJoinRequestsRead("c1"); err != nil {
		t.Fatalf("MarkGroupJoinRequestsRead: %v", err)
	}
	if markedReadConvo != "c1" {
		t.Fatalf("markedReadConvo = %q, want c1", markedReadConvo)
	}

	members, err := svc.GetConvoMembers("c1", "")
	if err != nil {
		t.Fatalf("GetConvoMembers: %v", err)
	}
	if members.Cursor != "next" || len(members.Members) != 1 || members.Members[0].Handle != "u1.bsky.social" {
		t.Fatalf("unexpected members: %+v", members)
	}

	if err := svc.SendMessageBatch([]string{"c1", "c2"}, "hello batch", "", ""); err != nil {
		t.Fatalf("SendMessageBatch: %v", err)
	}
	if batchCount != 2 {
		t.Fatalf("batchCount = %d, want 2", batchCount)
	}

	if err := svc.DeleteChatAccount(); err != nil {
		t.Fatalf("DeleteChatAccount: %v", err)
	}
	if !deletedAccount {
		t.Fatalf("expected DeleteChatAccount to call endpoint")
	}
}
