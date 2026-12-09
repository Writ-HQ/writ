package social

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"strconv"
	"time"
)

// standInLine is one message of the stand-in's made-up history: the
// person's (in) or the Page's. No text is a picture.
type standInLine struct {
	in   bool
	text string
}

// standInHistory is the stand-in's made-up history (decision 0039): for
// each conversation, the person's name (fictional), how long ago its last
// message was, and its messages, oldest first. The first is recent and
// ends with the person, so it arrives unread; the others are older.
var standInHistory = []struct {
	name     string
	ago      time.Duration
	messages []standInLine
}{
	{"Riley Example", time.Hour, []standInLine{
		{true, "Hello, my passport renewal has been waiting for eight weeks. Can the office help?"},
		{false, "Thank you for writing. Could you send us your application number?"},
		{true, "It is EX-0000-0000. Thank you."},
	}},
	{"Morgan Sample", 3 * 24 * time.Hour, []standInLine{
		{true, "Is the office open on the holiday Monday?"},
		{false, "The office is closed on Monday and open again on Tuesday at 9."},
	}},
	{"Casey Placeholder", 20 * 24 * time.Hour, []standInLine{
		{true, ""},
		{false, "Thank you for the picture of the pothole. We have passed it on to the city."},
	}},
}

// standInParticipant is the made-up id of the stand-in's person i on a
// Page.
func standInParticipant(pageID string, i int) string {
	sum := sha256.Sum256([]byte(pageID + "/history/" + strconv.Itoa(i)))
	return strconv.FormatUint(2_600_000_000_000_000+binary.BigEndian.Uint64(sum[:8])%100_000_000_000_000, 10)
}

// Conversations lists the made-up conversations, the latest first.
func (StandIn) Conversations(_ context.Context, page PageAccess, limit int) ([]Conversation, error) {
	if !validMetaID(page.PageID) || page.Token == "" {
		return nil, ErrRejected
	}
	now := time.Now().UTC().Truncate(time.Second)
	var out []Conversation
	for i, h := range standInHistory {
		if len(out) >= limit {
			break
		}
		who := standInParticipant(page.PageID, i)
		out = append(out, Conversation{
			ID: "t_" + who, UpdatedAt: now.Add(-h.ago),
			Participants: []Participant{{ID: who, Name: h.name}, {ID: page.PageID, Name: "Stand-in Page"}},
		})
	}
	return out, nil
}

// ConversationMessages gives a made-up conversation's messages, newest
// first, a minute apart.
func (StandIn) ConversationMessages(_ context.Context, page PageAccess, conversationID string, limit int) ([]HistoryMessage, error) {
	if !validMetaID(page.PageID) || page.Token == "" {
		return nil, ErrRejected
	}
	limit = min(limit, MaxHistoryMessages)
	now := time.Now().UTC().Truncate(time.Second)
	for i, h := range standInHistory {
		who := standInParticipant(page.PageID, i)
		if conversationID != "t_"+who {
			continue
		}
		var out []HistoryMessage
		last := now.Add(-h.ago)
		for k := len(h.messages) - 1; k >= 0 && len(out) < limit; k-- {
			line := h.messages[k]
			msg := HistoryMessage{
				ID:        "m_standin_" + page.PageID + "_" + strconv.Itoa(i) + "_" + strconv.Itoa(k),
				CreatedAt: last.Add(-time.Duration(len(h.messages)-1-k) * time.Minute),
				FromID:    page.PageID, ToIDs: []string{who}, Text: line.text,
			}
			if line.in {
				msg.FromID, msg.ToIDs = who, []string{page.PageID}
			}
			if line.text == "" {
				msg.Attachments = []string{"image"}
			}
			out = append(out, msg)
		}
		return out, nil
	}
	return nil, ErrRejected
}
