package social

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/social/socialdb"
)

// Comments on the accounts' posts come in the same webhook as messages
// (decision 0035), as changes: a Page's "feed" field, and an Instagram
// account's "comments" field. Both carry what Writ keeps (who, the text,
// the post), so nothing is asked of Meta while Meta waits.

// change is one entry of a webhook's changes.
type change struct {
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
}

// feedValue is a Page's feed change (Meta's Page webhook reference): Writ
// uses comments, and ignores posts, reactions and the rest.
type feedValue struct {
	Item      string `json:"item"`
	Verb      string `json:"verb"`
	CommentID string `json:"comment_id"`
	PostID    string `json:"post_id"`
	// ParentID is the post for a comment on it, or the comment a reply
	// answers.
	ParentID string `json:"parent_id"`
	Message  string `json:"message"`
	From     *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"from"`
	// CreatedTime is seconds since the epoch in Meta's examples, and an
	// ISO 8601 time in its reference: both are read.
	CreatedTime json.RawMessage `json:"created_time"`
	Post        *struct {
		PermalinkURL string `json:"permalink_url"`
	} `json:"post"`
}

// instagramCommentValue is an Instagram account's comments change. The
// comment's id is "comment_id" in Meta's current examples and "id" in its
// older ones: both are read.
type instagramCommentValue struct {
	ID        string `json:"id"`
	CommentID string `json:"comment_id"`
	ParentID  string `json:"parent_id"`
	Text      string `json:"text"`
	From      *struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	} `json:"from"`
	Media *struct {
		ID string `json:"id"`
	} `json:"media"`
}

// commentVerb is what happened to a comment.
type commentVerb int

const (
	commentAdded commentVerb = iota + 1
	commentEdited
	commentRemoved
	commentHidden
	commentShown
)

// commentEvent is a comment change, the same for both platforms.
type commentEvent struct {
	verb      commentVerb
	commentID string
	postID    string
	// parentID is the comment this one answers, "" for one on the post.
	parentID string
	fromID   string
	fromName string
	text     *string
	postURL  *string
	at       time.Time
}

// commentEvents reads the comment changes of an entry; anything else in
// it is left out.
func commentEvents(platform Platform, changes []change) []commentEvent {
	var out []commentEvent
	for _, c := range changes {
		var ev commentEvent
		var ok bool
		switch {
		case platform == Facebook && c.Field == "feed":
			ev, ok = feedComment(c.Value)
		case platform == Instagram && c.Field == "comments":
			ev, ok = instagramComment(c.Value)
		}
		if ok {
			out = append(out, ev)
		}
	}
	return out
}

func feedComment(raw json.RawMessage) (commentEvent, bool) {
	var v feedValue
	if json.Unmarshal(raw, &v) != nil || v.Item != "comment" {
		return commentEvent{}, false
	}
	ev := commentEvent{commentID: v.CommentID, postID: v.PostID, text: cleanTextTo(v.Message, maxCommentRunes),
		at: metaTime(v.CreatedTime)}
	switch v.Verb {
	case "add":
		ev.verb = commentAdded
	case "edited", "edit":
		ev.verb = commentEdited
		ev.at = time.Now()
	case "remove", "delete":
		ev.verb = commentRemoved
		ev.at = time.Now()
	case "hide":
		ev.verb = commentHidden
	case "unhide":
		ev.verb = commentShown
	default:
		return commentEvent{}, false
	}
	if v.ParentID != v.PostID && validCommentID(v.ParentID) {
		ev.parentID = v.ParentID
	}
	if v.From != nil {
		ev.fromID, ev.fromName = v.From.ID, cleanName(v.From.Name)
	}
	if v.Post != nil && validPostURL(v.Post.PermalinkURL) {
		u := v.Post.PermalinkURL
		ev.postURL = &u
	}
	return ev, validCommentID(ev.commentID)
}

// instagramComment reads a new Instagram comment. Meta documents no
// edits or removals of Instagram comments in the webhook.
func instagramComment(raw json.RawMessage) (commentEvent, bool) {
	var v instagramCommentValue
	if json.Unmarshal(raw, &v) != nil {
		return commentEvent{}, false
	}
	ev := commentEvent{verb: commentAdded, commentID: v.CommentID, parentID: v.ParentID,
		text: cleanTextTo(v.Text, maxCommentRunes), at: time.Now()}
	if ev.commentID == "" {
		ev.commentID = v.ID
	}
	if !validCommentID(ev.parentID) {
		ev.parentID = ""
	}
	if v.Media != nil {
		ev.postID = v.Media.ID
	}
	if v.From != nil {
		ev.fromID, ev.fromName = v.From.ID, cleanName(v.From.Username)
	}
	return ev, validCommentID(ev.commentID)
}

// metaTime reads a time Meta gives as seconds or as ISO 8601; now if it is
// neither, or more than a day ahead.
func metaTime(raw json.RawMessage) time.Time {
	now := time.Now()
	var at time.Time
	var secs int64
	var text string
	switch {
	case json.Unmarshal(raw, &secs) == nil && secs > 0:
		at = time.Unix(secs, 0)
	case json.Unmarshal(raw, &text) == nil:
		for _, layout := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
			if t, err := time.Parse(layout, text); err == nil {
				at = t
				break
			}
		}
		if at.IsZero() {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil && n > 0 {
				at = time.Unix(n, 0)
			}
		}
	}
	if at.IsZero() || at.After(now.Add(24*time.Hour)) {
		return now
	}
	return at
}

var (
	commentIDShape = regexp.MustCompile(`^[0-9]{1,30}(_[0-9]{1,30}){0,2}$`)
	postIDShape    = regexp.MustCompile(`^[0-9]{1,30}(_[0-9]{1,30})?$`)
	postURLShape   = regexp.MustCompile(`^https://([a-z0-9-]+\.)*(facebook\.com|instagram\.com)/`)
)

// validCommentID reports whether s is the shape of Meta's ids for
// comments: digits, or a Page comment's digits joined by underscores.
func validCommentID(s string) bool { return commentIDShape.MatchString(s) }

func validPostID(s string) bool { return postIDShape.MatchString(s) }

// validPostURL reports whether s is a post's address on Facebook or
// Instagram that Writ may show as a link.
func validPostURL(s string) bool {
	return len(s) <= 500 && postURLShape.MatchString(s) && !strings.ContainsAny(s, " \t\r\n\"<>")
}

// recordComment records one comment change, in the account's tenant.
func recordComment(ctx context.Context, tx pgx.Tx, account socialdb.FindAccountRow, accountExternalID string,
	ev commentEvent) error {
	q := socialdb.New(tx)
	if ev.verb != commentAdded {
		existing, err := q.FindCommentForUpdate(ctx, socialdb.FindCommentForUpdateParams{
			AccountID: account.AccountID, ExternalID: &ev.commentID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			if ev.verb != commentEdited {
				return nil
			}
			// An edit of a comment Writ never had (sent before the
			// Page was connected, or lost): kept as it is now.
			ev.verb = commentAdded
		} else if err != nil {
			return err
		} else {
			return changeComment(ctx, q, existing, ev)
		}
	}
	if ev.fromID == accountExternalID {
		return recordOwnComment(ctx, q, account.AccountID, ev)
	}
	if !validMetaID(ev.fromID) || !validPostID(ev.postID) {
		// Meta names who commented and on what; without both there is
		// no thread to put it in.
		return nil
	}
	var name *string
	if ev.fromName != "" {
		name = &ev.fromName
	}
	threadID, err := q.StartCommentThread(ctx, socialdb.StartCommentThreadParams{
		AccountID: account.AccountID, PostExternalID: &ev.postID, PostUrl: ev.postURL, ParticipantID: ev.fromID,
		ParticipantName: name, At: ev.at,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		row, ferr := q.FindCommentThreadForUpdate(ctx, socialdb.FindCommentThreadForUpdateParams{
			AccountID: account.AccountID, PostExternalID: &ev.postID, ParticipantID: ev.fromID,
		})
		threadID, err = row.ID, ferr
	}
	if err != nil {
		return err
	}
	var parent *string
	if ev.parentID != "" {
		parent = &ev.parentID
	}
	_, err = q.AddComment(ctx, socialdb.AddCommentParams{
		ThreadID: threadID, AccountID: account.AccountID, Direction: string(In), ExternalID: &ev.commentID,
		ParentExternalID: parent, Text: ev.text, Status: string(Received), OccurredAt: ev.at,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // had it already
	}
	if err != nil {
		return err
	}
	return q.NoteComment(ctx, socialdb.NoteCommentParams{ID: threadID, At: ev.at, ParticipantName: name, PostUrl: ev.postURL})
}

// changeComment records an edit, a removal, or a comment hidden or shown
// on Meta.
func changeComment(ctx context.Context, q *socialdb.Queries, c socialdb.SocialComment, ev commentEvent) error {
	switch ev.verb {
	case commentEdited:
		if c.RemovedAt != nil {
			return nil
		}
		if err := q.EditComment(ctx, socialdb.EditCommentParams{ID: c.ID, Text: ev.text, At: &ev.at}); err != nil {
			return err
		}
		if Direction(c.Direction) != In {
			return nil
		}
		// A changed comment is something new to read.
		return q.NoteComment(ctx, socialdb.NoteCommentParams{ID: c.ThreadID, At: ev.at})
	case commentRemoved:
		return q.RemoveComment(ctx, socialdb.RemoveCommentParams{ID: c.ID, At: &ev.at})
	case commentHidden, commentShown:
		return q.SetCommentHidden(ctx, socialdb.SetCommentHiddenParams{ID: c.ID, Hidden: ev.verb == commentHidden})
	}
	return nil
}

// recordOwnComment records a comment by the Page or account itself: a
// reply sent through Writ (matched to it, if the worker has not yet
// recorded Meta's id), or one made in Meta's own tools, which goes in the
// thread of the comment it answers. Its own comments on its posts, and
// replies to comments Writ does not have, are not anyone's thread.
func recordOwnComment(ctx context.Context, q *socialdb.Queries, accountID uuid.UUID, ev commentEvent) error {
	if ev.text != nil {
		threadID, err := q.MatchCommentEcho(ctx, socialdb.MatchCommentEchoParams{
			ExternalID: ev.commentID, AccountID: accountID, Text: *ev.text,
		})
		if err == nil {
			return q.NoteOutbound(ctx, socialdb.NoteOutboundParams{ID: threadID, At: ev.at})
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	if ev.parentID == "" {
		return nil
	}
	parent, err := q.FindCommentForUpdate(ctx, socialdb.FindCommentForUpdateParams{AccountID: accountID, ExternalID: &ev.parentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = q.AddComment(ctx, socialdb.AddCommentParams{
		ThreadID: parent.ThreadID, AccountID: accountID, Direction: string(Out), ExternalID: &ev.commentID,
		ParentExternalID: &ev.parentID, ReplyTo: uuid.NullUUID{UUID: parent.ID, Valid: true}, Text: ev.text,
		Status: string(Sent), OccurredAt: ev.at,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return q.NoteOutbound(ctx, socialdb.NoteOutboundParams{ID: parent.ThreadID, At: ev.at})
}
