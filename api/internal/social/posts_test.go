package social

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/apierror"
	"github.com/Writ-HQ/writ/api/internal/auth"
	"github.com/Writ-HQ/writ/api/internal/tenants"
)

func TestCheckPost(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	ok := NewPost{AccountID: uuid.New(), Text: "Office hours this Friday, 9 to 5."}
	str := func(s string) *string { return &s }
	at := func(d time.Duration) *time.Time { t := now.Add(d); return &t }
	if err := checkPost(ok, now); err != nil {
		t.Errorf("a plain post: %v", err)
	}
	good := ok
	good.Link, good.ScheduledFor = str("https://example.org/office-hours"), at(time.Hour)
	if err := checkPost(good, now); err != nil {
		t.Errorf("with a link and a time: %v", err)
	}
	for name, c := range map[string]struct {
		change   func(*NewPost)
		field    string
		required bool
	}{
		"no account":      {func(p *NewPost) { p.AccountID = uuid.Nil }, "account_id", true},
		"no text":         {func(p *NewPost) { p.Text = " \n" }, "text", true},
		"too long":        {func(p *NewPost) { p.Text = strings.Repeat("é", MaxPostRunes+1) }, "text", false},
		"a zero byte":     {func(p *NewPost) { p.Text = "a\x00b" }, "text", false},
		"not UTF-8":       {func(p *NewPost) { p.Text = "\xff" }, "text", false},
		"a link not http": {func(p *NewPost) { p.Link = str("javascript:alert(1)") }, "link", false},
		"a link, no host": {func(p *NewPost) { p.Link = str("https://") }, "link", false},
		"a link, a space": {func(p *NewPost) { p.Link = str("https://example.org/a b") }, "link", false},
		"a long link":     {func(p *NewPost) { p.Link = str("https://example.org/" + strings.Repeat("a", 2000)) }, "link", false},
		"a time passed":   {func(p *NewPost) { p.ScheduledFor = at(-time.Minute) }, "scheduled_for", false},
		"a time of now":   {func(p *NewPost) { p.ScheduledFor = at(0) }, "scheduled_for", false},
	} {
		p := ok
		c.change(&p)
		var invalidErr *InvalidError
		if err := checkPost(p, now); !errors.As(err, &invalidErr) || invalidErr.Field != c.field || invalidErr.Required != c.required {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	// Exactly the limit is allowed.
	p := ok
	p.Text = strings.Repeat("é", MaxPostRunes)
	if err := checkPost(p, now); err != nil {
		t.Errorf("%d characters: %v", MaxPostRunes, err)
	}
}

func TestStandInPublish(t *testing.T) {
	s := StandIn{Dir: filepath.Join(t.TempDir(), "social")}
	ctx := context.Background()
	page := PostTarget{Platform: Facebook, AccountID: "100000000000123", Token: "standin-page-secret"}
	id, err := s.Publish(ctx, page, OutgoingPost{Text: "Office hours this Friday.", Link: "https://example.org/hours"})
	if err != nil || !strings.HasPrefix(id, page.AccountID+"_") {
		t.Fatalf("Publish() = %q, %v", id, err)
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	if len(files) != 1 {
		t.Fatalf("Publish() wrote %d files", len(files))
	}
	raw, _ := os.ReadFile(files[0])
	var written standInPost
	if err := json.Unmarshal(raw, &written); err != nil || written.ID != id || written.Account != page.AccountID ||
		written.Text != "Office hours this Friday." || written.Link != "https://example.org/hours" {
		t.Errorf("the file holds %s", raw)
	}
	if strings.Contains(string(raw), page.Token) {
		t.Error("the file holds the token")
	}
	if _, err := s.Publish(ctx, page, OutgoingPost{Text: "rejected"}); !errors.Is(err, ErrRejected) {
		t.Errorf("Publish(rejected) error = %v", err)
	}
}

func TestStandInInstagram(t *testing.T) {
	s := StandIn{Dir: filepath.Join(t.TempDir(), "social")}
	ctx := context.Background()
	insta := PostTarget{Platform: Instagram, AccountID: "17800000000000123", Token: "standin-ig-secret"} //nolint:gosec // fictional
	post := OutgoingPost{Text: "Our new office is open.", Pictures: []OutgoingPicture{{AltText: "The office's front door"}}}
	// As Meta: no picture, no container; no container, nothing published.
	if _, err := s.Prepare(ctx, insta, OutgoingPost{Text: "Words only."}); !errors.Is(err, ErrRejected) {
		t.Errorf("Prepare(no picture) = %v", err)
	}
	if _, err := s.Publish(ctx, insta, post); !errors.Is(err, ErrRejected) {
		t.Errorf("Publish(no container) = %v", err)
	}
	container, err := s.Prepare(ctx, insta, post)
	if err != nil || !validMetaID(container) {
		t.Fatalf("Prepare() = %q, %v", container, err)
	}
	if st, err := s.ContainerStatus(ctx, insta, container); err != nil || st != ContainerFinished {
		t.Errorf("ContainerStatus() = %s, %v", st, err)
	}
	post.Container = container
	id, err := s.Publish(ctx, insta, post)
	if err != nil || !validMetaID(id) {
		t.Fatalf("Publish() = %q, %v", id, err)
	}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	raw, _ := os.ReadFile(files[0])
	var written standInPost
	if err := json.Unmarshal(raw, &written); err != nil || written.Platform != Instagram || written.Container != container ||
		len(written.Pictures) != 1 || written.Pictures[0].AltText != "The office's front door" {
		t.Errorf("the file holds %s", raw)
	}
}

func TestProblemPostState(t *testing.T) {
	ctx := context.Background()
	status, body := problem(ctx, wrap("approving", ErrPostState))
	if status != http.StatusConflict || body.Code != apierror.Conflict {
		t.Errorf("problem(ErrPostState) = %d %s", status, body.Code)
	}
}

// Posts are refused to roles without the permission, and when Meta is
// off, before the database is touched.
func TestPostsRefusedBeforeReading(t *testing.T) {
	ctx := context.Background()
	user := auth.User{ID: uuid.New()}
	member := func(r tenants.Role) tenants.Membership {
		return tenants.Membership{Tenant: tenants.Tenant{ID: uuid.New()}, Role: r}
	}
	volunteer, staff, admin := member(tenants.RoleVolunteer), member(tenants.RoleStaff), member(tenants.RoleAdmin)
	s := NewService(nil, nil, Options{})
	id := uuid.New()
	post := NewPost{AccountID: uuid.New(), Text: "Hello"}
	checks := map[string]error{}
	_, _, checks["volunteer lists"] = s.ListPosts(ctx, user, volunteer, PostFilter{}, "", 0)
	_, checks["volunteer reads"] = s.GetPost(ctx, user, volunteer, id)
	_, checks["volunteer writes"] = s.CreatePost(ctx, user, volunteer, post)
	_, checks["volunteer changes"] = s.UpdatePost(ctx, user, volunteer, id, PostPatch{})
	checks["volunteer deletes"] = s.DeletePost(ctx, user, volunteer, id)
	_, checks["volunteer submits"] = s.SubmitPost(ctx, user, volunteer, id)
	_, checks["staff approves"] = s.ApprovePost(ctx, user, staff, id)
	_, checks["staff rejects"] = s.RejectPost(ctx, user, staff, id, "No")
	for name, err := range checks {
		if !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: error = %v, want ErrForbidden", name, err)
		}
	}
	if _, err := s.ApprovePost(ctx, user, admin, id); !errors.Is(err, ErrOff) {
		t.Errorf("ApprovePost() with Meta off error = %v, want ErrOff", err)
	}
	var invalidErr *InvalidError
	for name, err := range map[string]error{
		"no note":        second(s.RejectPost(ctx, user, admin, id, "  ")),
		"a long note":    second(s.RejectPost(ctx, user, admin, id, strings.Repeat("a", MaxNoteRunes+1))),
		"no text":        second(s.CreatePost(ctx, user, staff, NewPost{AccountID: uuid.New()})),
		"link and clear": second(s.UpdatePost(ctx, user, staff, id, PostPatch{Link: &post.Text, ClearLink: true})),
		"time and clear": second(s.UpdatePost(ctx, user, staff, id, PostPatch{ScheduledFor: &time.Time{}, ClearSchedule: true})),
	} {
		if !errors.As(err, &invalidErr) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	bad := PostStatus("archived")
	if _, _, err := s.ListPosts(ctx, user, staff, PostFilter{Status: &bad}, "", 0); !errors.As(err, &invalidErr) {
		t.Errorf("ListPosts() with a bad status error = %v", err)
	}
	if _, _, err := s.ListPosts(ctx, user, staff, PostFilter{Order: "oldest"}, "", 0); !errors.As(err, &invalidErr) {
		t.Errorf("ListPosts() with a bad order error = %v", err)
	}
}

func second[T any](_ T, err error) error { return err }
