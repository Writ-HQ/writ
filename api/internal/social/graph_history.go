package social

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// This file is the Graph API's side of importing a Page's earlier
// Messenger conversations (decision 0039), from Meta's Messenger Platform
// "Conversations API" and its Page conversations and Message references:
//
//   - GET /{page-id}/conversations?platform=messenger lists the Page's
//     conversations, the most recently active first (cursor paging; Meta
//     offers no paging by time there);
//   - a conversation's messages are listed newest first, but Meta gives
//     the details (sender, text, attachments) of its 20 most recent only:
//     asking for an older one is an error.
//
// Both need a Page token from someone who can do the MESSAGING task, with
// pages_manage_metadata, pages_read_engagement and pages_messaging.

const (
	// conversationsPageSize is how many conversations one call asks for.
	conversationsPageSize = 25
	// maxConversationPages bounds how many pages of conversations are read.
	maxConversationPages = 20
	// historyMessageFields are the fields of a message the import reads.
	// from and to carry ids (and names, which are not kept).
	historyMessageFields = "id,created_time,from,to,message,attachments"
)

var (
	conversationIDShape = regexp.MustCompile(`^[A-Za-z0-9_.:=-]{1,200}$`)
)

// validConversationID reports whether s is the shape of Meta's ids for
// conversations (t_ and digits, in Meta's examples).
func validConversationID(s string) bool { return conversationIDShape.MatchString(s) }

// validMessageID reports whether s can be Meta's id for a message, as the
// webhook's mid is taken (at most 300 characters), without spaces or
// control characters.
func validMessageID(s string) bool {
	if s == "" || len(s) > 300 {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

type graphPaging struct {
	Cursors struct {
		After string `json:"after"`
	} `json:"cursors"`
	Next string `json:"next"`
}

type graphConversations struct {
	Data []struct {
		ID           string          `json:"id"`
		UpdatedTime  json.RawMessage `json:"updated_time"`
		Participants struct {
			Data []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
		} `json:"participants"`
	} `json:"data"`
	Paging graphPaging `json:"paging"`
}

// Conversations lists the Page's Messenger conversations, the most
// recently active first, at most limit.
func (g *Graph) Conversations(ctx context.Context, page PageAccess, limit int) ([]Conversation, error) {
	const doing = "listing conversations"
	if !validMetaID(page.PageID) {
		return nil, &GraphError{Doing: doing, Status: http.StatusBadRequest}
	}
	var out []Conversation
	after := ""
	for range maxConversationPages {
		if len(out) >= limit {
			break
		}
		params := url.Values{
			"platform": {"messenger"},
			"fields":   {"id,updated_time,participants"},
			"limit":    {strconv.Itoa(min(conversationsPageSize, limit-len(out)))},
		}
		if after != "" {
			params.Set("after", after)
		}
		var got graphConversations
		if err := g.call(ctx, doing, http.MethodGet, "/"+page.PageID+"/conversations", params, page.Token, &got); err != nil {
			return nil, err
		}
		for _, c := range got.Data {
			if !validConversationID(c.ID) || len(out) >= limit {
				continue
			}
			conv := Conversation{ID: c.ID, UpdatedAt: metaTime(c.UpdatedTime)}
			for _, p := range c.Participants.Data {
				if validMetaID(p.ID) {
					conv.Participants = append(conv.Participants, Participant{ID: p.ID, Name: p.Name})
				}
			}
			out = append(out, conv)
		}
		if got.Paging.Next == "" || got.Paging.Cursors.After == "" || len(got.Data) == 0 {
			break
		}
		after = got.Paging.Cursors.After
	}
	return out, nil
}

type graphMessage struct {
	ID          string          `json:"id"`
	CreatedTime json.RawMessage `json:"created_time"`
	From        *struct {
		ID string `json:"id"`
	} `json:"from"`
	To struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	} `json:"to"`
	Message     string `json:"message"`
	Attachments struct {
		Data []struct {
			ImageData json.RawMessage `json:"image_data"`
			VideoData json.RawMessage `json:"video_data"`
			FileURL   string          `json:"file_url"`
		} `json:"data"`
	} `json:"attachments"`
}

type graphConversationMessages struct {
	Messages struct {
		Data []graphMessage `json:"data"`
	} `json:"messages"`
}

// ConversationMessages returns a conversation's most recent messages,
// newest first: at most limit, and never more than MaxHistoryMessages,
// the most Meta gives the details of. It asks for them in one call (the
// messages field of the conversation, with each message's fields). If
// Meta refuses that, it lists the messages' ids and asks for each, and
// leaves out a message Meta refuses to give (one older than the 20, or
// deleted): the others are still worth having.
func (g *Graph) ConversationMessages(ctx context.Context, page PageAccess, conversationID string, limit int) ([]HistoryMessage, error) {
	const doing = "reading a conversation"
	if !validConversationID(conversationID) {
		return nil, &GraphError{Doing: doing, Status: http.StatusBadRequest}
	}
	limit = max(1, min(limit, MaxHistoryMessages))
	path := "/" + url.PathEscape(conversationID)
	var got graphConversationMessages
	err := g.call(ctx, doing, http.MethodGet, path, url.Values{
		"fields": {"messages.limit(" + strconv.Itoa(limit) + "){" + historyMessageFields + "}"},
	}, page.Token, &got)
	if err == nil {
		return historyMessages(got.Messages.Data, limit), nil
	}
	if !errors.Is(err, ErrRejected) || errors.Is(err, ErrNeedsReconnect) {
		return nil, err
	}
	// One message by one.
	var ids graphConversationMessages
	if err := g.call(ctx, doing, http.MethodGet, path, url.Values{
		"fields": {"messages.limit(" + strconv.Itoa(limit) + "){id,created_time}"},
	}, page.Token, &ids); err != nil {
		return nil, err
	}
	var details []graphMessage
	for _, m := range ids.Messages.Data {
		if !validMessageID(m.ID) {
			continue
		}
		var one graphMessage
		err := g.call(ctx, "reading a message", http.MethodGet, "/"+url.PathEscape(m.ID), url.Values{
			"fields": {historyMessageFields},
		}, page.Token, &one)
		if errors.Is(err, ErrRejected) && !errors.Is(err, ErrNeedsReconnect) {
			continue
		}
		if err != nil {
			return nil, err
		}
		details = append(details, one)
	}
	return historyMessages(details, limit), nil
}

// historyMessages keeps the messages Writ can store, newest first, at
// most limit.
func historyMessages(in []graphMessage, limit int) []HistoryMessage {
	out := make([]HistoryMessage, 0, min(len(in), limit))
	for _, m := range in {
		if !validMessageID(m.ID) || m.From == nil || !validMetaID(m.From.ID) {
			continue
		}
		h := HistoryMessage{ID: m.ID, CreatedAt: metaTime(m.CreatedTime), FromID: m.From.ID, Text: m.Message}
		for _, to := range m.To.Data {
			if validMetaID(to.ID) {
				h.ToIDs = append(h.ToIDs, to.ID)
			}
		}
		for _, a := range m.Attachments.Data {
			switch {
			case len(a.ImageData) > 0 && string(a.ImageData) != "null":
				h.Attachments = append(h.Attachments, "image")
			case len(a.VideoData) > 0 && string(a.VideoData) != "null":
				h.Attachments = append(h.Attachments, "video")
			default:
				h.Attachments = append(h.Attachments, "file")
			}
		}
		out = append(out, h)
	}
	slices.SortStableFunc(out, func(a, b HistoryMessage) int { return b.CreatedAt.Compare(a.CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
