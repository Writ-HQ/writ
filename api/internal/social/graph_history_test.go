package social

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Importing a Page's earlier conversations (decision 0039) against a
// fake Graph API. Everyone is fictional.

const (
	histPage   = "101000000000001"
	histPerson = "2400000000000001"
)

// fakeMessage is a message as the Graph API gives it.
func fakeMessage(id, at, from, to, text, attachments string) string {
	return fmt.Sprintf(`{"id":%q,"created_time":%q,"from":{"id":%q,"name":"Someone","email":"x@example.test"},`+
		`"to":{"data":[{"id":%q,"name":"Someone else"}]},"message":%q%s}`, id, at, from, to, text, attachments)
}

func TestGraphConversations(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		if c.Method != http.MethodGet || c.Path != "/v27.0/"+histPage+"/conversations" {
			return 404, graphErr(803, 0, "OAuthException")
		}
		switch c.Params.Get("after") {
		case "":
			return 200, `{"data":[` +
				`{"id":"t_10001","updated_time":"2026-12-08T15:04:05+0000","participants":{"data":[` +
				`{"id":"` + histPerson + `","name":"Jordan Example","email":"j@example.test"},{"id":"` + histPage + `","name":"Example Office"}]}},` +
				`{"id":"t bad id","updated_time":"2026-12-07T15:04:05+0000"},` +
				`{"id":"t_10002","updated_time":"2026-12-01T10:00:00+0000","participants":{"data":[{"id":"2400000000000002","name":"Sam Example"}]}}` +
				`],"paging":{"cursors":{"before":"B1","after":"A1"},"next":"https://graph.facebook.com/next"}}`
		case "A1":
			return 200, `{"data":[{"id":"t_10003","updated_time":"2026-11-20T10:00:00+0000"},{"id":"t_10004","updated_time":"2026-11-19T10:00:00+0000"}],` +
				`"paging":{"cursors":{"before":"B2","after":"A2"},"next":"https://graph.facebook.com/next"}}`
		}
		return 200, `{"data":[]}`
	})
	page := PageAccess{PageID: histPage, Token: "page-token-1"}
	got, err := g.Conversations(context.Background(), page, 3)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(got))
	for i, c := range got {
		ids[i] = c.ID
	}
	if !slices.Equal(ids, []string{"t_10001", "t_10002", "t_10003"}) {
		t.Fatalf("conversations = %v", ids)
	}
	if want := time.Date(2026, 12, 8, 15, 4, 5, 0, time.UTC); !got[0].UpdatedAt.Equal(want) {
		t.Errorf("updated = %v", got[0].UpdatedAt)
	}
	if len(got[0].Participants) != 2 || got[0].Participants[0] != (Participant{ID: histPerson, Name: "Jordan Example"}) {
		t.Errorf("participants = %+v", got[0].Participants)
	}
	calls := f.took()
	if len(calls) != 2 {
		t.Fatalf("%d calls", len(calls))
	}
	first, second := calls[0].Params, calls[1].Params
	if first.Get("platform") != "messenger" || first.Get("fields") != "id,updated_time,participants" ||
		first.Get("limit") != "3" || first.Get("access_token") != "page-token-1" || first.Get("after") != "" {
		t.Errorf("first call = %v", first)
	}
	// The next page starts after Meta's cursor and asks only for what is
	// still wanted.
	if second.Get("after") != "A1" || second.Get("limit") != "1" {
		t.Errorf("second call = %v", second)
	}

	if _, err := g.Conversations(context.Background(), PageAccess{PageID: "../me", Token: "t"}, 10); !errors.Is(err, ErrRejected) {
		t.Errorf("Conversations(not an id) error = %v", err)
	}
}

func TestGraphConversationMessages(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		if c.Path != "/v27.0/t_10001" {
			return 404, graphErr(803, 0, "OAuthException")
		}
		return 200, `{"id":"t_10001","messages":{"data":[` +
			fakeMessage("m_3", "2026-12-08T15:04:05+0000", histPage, histPerson, "Thank you, we will call you.", "") + `,` +
			fakeMessage("m_2", "2026-12-08T15:00:00+0000", histPerson, histPage, "",
				`,"attachments":{"data":[{"id":"a1","image_data":{"url":"https://example.test/i.jpg","width":1,"height":1}},`+
					`{"id":"a2","video_data":{"url":"https://example.test/v.mp4"}},{"id":"a3","file_url":"https://example.test/f.pdf"}]}`) + `,` +
			fakeMessage("m_1", "2026-12-08T14:00:00+0000", histPerson, histPage, "Hello, can the office help with my pension?", "") +
			`]}}`
	})
	page := PageAccess{PageID: histPage, Token: "page-token-1"}
	got, err := g.ConversationMessages(context.Background(), page, "t_10001", 50)
	if err != nil {
		t.Fatal(err)
	}
	calls := f.took()
	// One call, never asking for more than the 20 Meta gives the details of.
	if len(calls) != 1 || calls[0].Params.Get("fields") != "messages.limit(20){id,created_time,from,to,message,attachments}" {
		t.Fatalf("calls = %+v", calls)
	}
	if len(got) != 3 || got[0].ID != "m_3" || got[2].ID != "m_1" {
		t.Fatalf("messages = %+v", got)
	}
	if got[0].FromID != histPage || !slices.Equal(got[0].ToIDs, []string{histPerson}) || got[0].Text != "Thank you, we will call you." {
		t.Errorf("the Page's message = %+v", got[0])
	}
	if got[1].FromID != histPerson || got[1].Text != "" || !slices.Equal(got[1].Attachments, []string{"image", "video", "file"}) {
		t.Errorf("the attachments = %+v", got[1])
	}
	if want := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC); !got[2].CreatedAt.Equal(want) {
		t.Errorf("created = %v", got[2].CreatedAt)
	}

	if _, err := g.ConversationMessages(context.Background(), page, "t_1/../me", 20); !errors.Is(err, ErrRejected) {
		t.Errorf("ConversationMessages(not an id) error = %v", err)
	}
}

// When Meta refuses the conversation's messages in one call, they are
// asked for one by one; one Meta refuses (older than the 20 most recent,
// or deleted) is left out, and the rest are kept.
func TestGraphConversationMessagesOneByOne(t *testing.T) {
	g, f := newFakeGraph(t, func(c graphCall) (int, string) {
		switch {
		case c.Path == "/v27.0/t_10001" && strings.Contains(c.Params.Get("fields"), "message,"):
			return 400, graphErr(100, 0, "OAuthException")
		case c.Path == "/v27.0/t_10001":
			if c.Params.Get("fields") != "messages.limit(5){id,created_time}" {
				return 400, graphErr(100, 0, "OAuthException")
			}
			return 200, `{"messages":{"data":[{"id":"m_2","created_time":"2026-12-08T15:00:00+0000"},` +
				`{"id":"m_old","created_time":"2026-01-01T15:00:00+0000"},{"id":"m_1","created_time":"2026-12-08T14:00:00+0000"}]}}`
		case c.Path == "/v27.0/m_old":
			// What Meta answers for a message older than the 20 most recent.
			return 400, graphErr(100, 0, "OAuthException")
		case c.Path == "/v27.0/m_2":
			return 200, fakeMessage("m_2", "2026-12-08T15:00:00+0000", histPage, histPerson, "Yes.", "")
		case c.Path == "/v27.0/m_1":
			return 200, fakeMessage("m_1", "2026-12-08T14:00:00+0000", histPerson, histPage, "Are you open?", "")
		}
		return 404, graphErr(803, 0, "OAuthException")
	})
	got, err := g.ConversationMessages(context.Background(), PageAccess{PageID: histPage, Token: "t"}, "t_10001", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "m_2" || got[1].ID != "m_1" {
		t.Fatalf("messages = %+v", got)
	}
	for _, c := range f.took() {
		if strings.HasPrefix(c.Path, "/v27.0/m_") && c.Params.Get("fields") != historyMessageFields {
			t.Errorf("%s fields = %q", c.Path, c.Params.Get("fields"))
		}
	}
}

func TestGraphHistoryErrors(t *testing.T) {
	cases := []struct {
		name   string
		answer string
		status int
		is     error
		not    error
	}{
		{"token expired", graphErr(190, 463, "OAuthException"), 400, ErrNeedsReconnect, nil},
		{"Messenger rate limit", graphErr(80006, 0, "OAuthException"), 400, ErrThrottled, ErrRejected},
		{"permission missing", graphErr(200, 0, "OAuthException"), 403, ErrRejected, ErrNeedsReconnect},
		{"Meta's trouble", graphErr(2, 0, "OAuthException"), 500, nil, ErrRejected},
	}
	for _, c := range cases {
		g, _ := newFakeGraph(t, func(graphCall) (int, string) { return c.status, c.answer })
		_, err := g.Conversations(context.Background(), PageAccess{PageID: histPage, Token: "secret-page-token"}, 10)
		if err == nil || (c.is != nil && !errors.Is(err, c.is)) || (c.not != nil && errors.Is(err, c.not)) {
			t.Errorf("%s: Conversations error = %v", c.name, err)
		}
		_, err = g.ConversationMessages(context.Background(), PageAccess{PageID: histPage, Token: "secret-page-token"}, "t_1", 20)
		if err == nil || (c.is != nil && !errors.Is(err, c.is)) || (c.not != nil && errors.Is(err, c.not)) {
			t.Errorf("%s: ConversationMessages error = %v", c.name, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret-page-token") {
			t.Errorf("%s: the error holds the token: %v", c.name, err)
		}
	}
	// A token refused while reading one message by one stops the import.
	g, _ := newFakeGraph(t, func(c graphCall) (int, string) {
		switch {
		case c.Path == "/v27.0/t_1" && strings.Contains(c.Params.Get("fields"), "message,"):
			return 400, graphErr(100, 0, "OAuthException")
		case c.Path == "/v27.0/t_1":
			return 200, `{"messages":{"data":[{"id":"m_1","created_time":"2026-12-08T14:00:00+0000"}]}}`
		}
		return 400, graphErr(190, 460, "OAuthException")
	})
	if _, err := g.ConversationMessages(context.Background(), PageAccess{PageID: histPage, Token: "t"}, "t_1", 20); !errors.Is(err, ErrNeedsReconnect) {
		t.Errorf("one by one, token refused: error = %v", err)
	}
}

func TestStandInHistory(t *testing.T) {
	ctx := context.Background()
	page := PageAccess{PageID: histPage, Token: "standin-page"}
	convs, err := StandIn{}.Conversations(ctx, page, 100)
	if err != nil || len(convs) != 3 {
		t.Fatalf("Conversations = %v, %v", convs, err)
	}
	again, _ := StandIn{}.Conversations(ctx, page, 2)
	if len(again) != 2 || again[0].ID != convs[0].ID {
		t.Errorf("the same Page's conversations differ: %v, %v", again, convs)
	}
	other, _ := StandIn{}.Conversations(ctx, PageAccess{PageID: "101000000000002", Token: "t"}, 100)
	if other[0].ID == convs[0].ID {
		t.Error("two Pages share conversations")
	}
	for _, c := range convs {
		person, name := participantOf(c, histPage)
		if !validMetaID(person) || name == "" || !validConversationID(c.ID) {
			t.Errorf("conversation %+v", c)
		}
		msgs, err := StandIn{}.ConversationMessages(ctx, page, c.ID, 20)
		if err != nil || len(msgs) < 2 {
			t.Fatalf("ConversationMessages(%s) = %v, %v", c.ID, msgs, err)
		}
		for i, m := range msgs {
			if !validMessageID(m.ID) || (m.FromID != person && m.FromID != histPage) {
				t.Errorf("message %+v", m)
			}
			if i > 0 && !m.CreatedAt.Before(msgs[i-1].CreatedAt) {
				t.Errorf("messages not newest first: %+v", msgs)
			}
		}
	}
	if msgs, _ := (StandIn{}).ConversationMessages(ctx, page, convs[0].ID, 1); len(msgs) != 1 {
		t.Errorf("limit 1 gave %d", len(msgs))
	}
	if _, err := (StandIn{}).ConversationMessages(ctx, page, "t_0", 20); !errors.Is(err, ErrRejected) {
		t.Errorf("an unknown conversation: %v", err)
	}
}

func TestImportedTriage(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		from   string
		ago    time.Duration
		status ThreadStatus
		unread bool
	}{
		{histPerson, time.Hour, Open, true},
		{histPerson, 23 * time.Hour, Open, true},
		{histPerson, 25 * time.Hour, Done, false},
		{histPage, time.Hour, Done, false},
	}
	for _, c := range cases {
		status, unread := importedTriage(HistoryMessage{FromID: c.from, CreatedAt: now.Add(-c.ago)}, histPerson, now)
		if status != c.status || unread != c.unread {
			t.Errorf("last from %s %v ago: %s, unread %v", c.from, c.ago, status, unread)
		}
	}
}

func TestParticipants(t *testing.T) {
	c := Conversation{ID: "t_1", Participants: []Participant{{ID: histPage, Name: "Office"}, {ID: histPerson, Name: " Jordan\tExample "}}}
	if id, name := participantOf(c, histPage); id != histPerson || name != "Jordan Example" {
		t.Errorf("participantOf = %q, %q", id, name)
	}
	if id, _ := participantOf(Conversation{ID: "t_1"}, histPage); id != "" {
		t.Errorf("participantOf(none) = %q", id)
	}
	msgs := []HistoryMessage{{FromID: histPage, ToIDs: []string{histPerson}}}
	if got := participantFromMessages(msgs, histPage); got != histPerson {
		t.Errorf("participantFromMessages = %q", got)
	}
	if got := participantFromMessages(nil, histPage); got != "" {
		t.Errorf("participantFromMessages(none) = %q", got)
	}
	for id, ok := range map[string]bool{"m_abc-DEF_123": true, "": false, "m 1": false, strings.Repeat("m", 301): false} {
		if validMessageID(id) != ok {
			t.Errorf("validMessageID(%q) = %v", id, !ok)
		}
	}
	for id, ok := range map[string]bool{"t_10001": true, "t_1/../me": false, "": false, "t 1": false} {
		if validConversationID(id) != ok {
			t.Errorf("validConversationID(%q) = %v", id, !ok)
		}
	}
}
