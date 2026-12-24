package database_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/purge"
)

func seedAsk(t *testing.T, tenantID, userID uuid.UUID, age time.Duration, people ...uuid.UUID) uuid.UUID {
	t.Helper()
	if people == nil {
		people = []uuid.UUID{}
	}
	var id uuid.UUID
	if err := db.Superuser.QueryRow(t.Context(),
		"INSERT INTO ask_conversations (tenant_id, user_id, person_ids, created_at) VALUES ($1, $2, $3, $4) RETURNING id",
		tenantID, userID, people, time.Now().Add(-age)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Superuser.Exec(t.Context(),
		"INSERT INTO ask_messages (tenant_id, user_id, conversation_id, question) VALUES ($1, $2, $3, 'Who is waiting?')", tenantID, userID, id); err != nil {
		t.Fatal(err)
	}
	// With the plan an answer may carry (decision 0103).
	if _, err := db.Superuser.Exec(t.Context(), `INSERT INTO ask_plan_items (tenant_id, user_id, conversation_id, message_id, position, kind, text, assignee_id)
		SELECT tenant_id, user_id, conversation_id, id, 1, 'task', 'Call them', user_id FROM ask_messages WHERE conversation_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Ask Writ's conversations (decision 0102) are one member's, in one
// workspace: nobody else reads or writes them, in that workspace or any
// other.
func TestAskConversationsArePrivate(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	own := seedAsk(t, f.a.tenant.ID, f.a.user.ID, 0)
	// Someone else in the same workspace, someone in another, and the same
	// person in another.
	others := []uuid.UUID{
		seedAsk(t, f.a.tenant.ID, f.b.user.ID, 0),
		seedAsk(t, f.b.tenant.ID, f.b.user.ID, 0),
		seedAsk(t, f.b.tenant.ID, f.a.user.ID, 0),
	}
	in := func(sql string, args ...any) (int64, error) {
		var n int64
		err := inUserAndTenant(t, f.a.tenant.ID, f.a.user.ID, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	for sql, column := range map[string]string{"SELECT id FROM ask_conversations": "id", "SELECT conversation_id FROM ask_messages": "conversation_id",
		"SELECT conversation_id FROM ask_plan_items": "conversation_id"} {
		if n, err := in(sql); err != nil || n != 1 {
			t.Errorf("%s: %d rows (%v), want their own one", sql, n, err)
		}
		if n, err := in(sql+" WHERE "+column+" = $1", own); err != nil || n != 1 {
			t.Errorf("%s: own row not seen (%v)", sql, err)
		}
	}
	for _, id := range others {
		if n, err := in("UPDATE ask_conversations SET person_ids = '{}' WHERE id = $1", id); err != nil || n != 0 {
			t.Errorf("changed %d of another's conversations (%v)", n, err)
		}
		if n, err := in("UPDATE ask_messages SET question = 'x' WHERE conversation_id = $1", id); err != nil || n != 0 {
			t.Errorf("changed %d of another's messages (%v)", n, err)
		}
		if n, err := in("UPDATE ask_plan_items SET text = 'x' WHERE conversation_id = $1", id); err != nil || n != 0 {
			t.Errorf("changed %d of another's plan items (%v)", n, err)
		}
		// Nor can a message of theirs be put in it.
		_, err := in("INSERT INTO ask_messages (tenant_id, user_id, conversation_id, question, status, answered_at) VALUES ($1, $2, $3, 'x', 'failed', now())", f.a.tenant.ID, f.a.user.ID, id)
		requireSQLState(t, err, "23503")
	}
	for _, who := range [][2]uuid.UUID{{f.a.tenant.ID, f.b.user.ID}, {f.b.tenant.ID, f.a.user.ID}} {
		_, err := in("INSERT INTO ask_conversations (tenant_id, user_id) VALUES ($1, $2)", who[0], who[1])
		requireSQLState(t, err, insufficientPrivilege)
		_, err = in("INSERT INTO ask_messages (tenant_id, user_id, conversation_id, question) VALUES ($1, $2, $3, 'x')", who[0], who[1], own)
		requireSQLState(t, err, insufficientPrivilege)
		_, err = in(`INSERT INTO ask_plan_items (tenant_id, user_id, conversation_id, message_id, position, kind, text, assignee_id)
			SELECT $1, $2, conversation_id, id, 2, 'task', 'x', $2 FROM ask_messages WHERE conversation_id = $3`, who[0], who[1], own)
		requireSQLState(t, err, insufficientPrivilege)
	}
	for _, table := range []string{"ask_conversations", "ask_messages", "ask_plan_items"} {
		_, err := in("DELETE FROM " + table)
		requireSQLState(t, err, insufficientPrivilege)
	}
	// One question at a time.
	_, err := in("INSERT INTO ask_messages (tenant_id, user_id, conversation_id, question) VALUES ($1, $2, $3, 'x')", f.a.tenant.ID, f.a.user.ID, own)
	requireSQLState(t, err, "23505")
}

// Conversations go after 30 days, and at once when someone whose record
// they used is erased, whoever asked.
func TestPurgeRemovesAskConversations(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	store := newStore(t)
	tenant := f.a.tenant.ID
	var alex, sam uuid.UUID
	for name, id := range map[string]*uuid.UUID{"Alex": &alex, "Sam": &sam} {
		if err := db.Superuser.QueryRow(ctx, "INSERT INTO people (tenant_id, first_name) VALUES ($1, $2) RETURNING id", tenant, name).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	const day = 24 * time.Hour
	seedAsk(t, tenant, f.a.user.ID, 31*day)
	kept := seedAsk(t, tenant, f.a.user.ID, 29*day, sam)
	seedAsk(t, tenant, f.a.user.ID, 0, sam, alex)
	seedAsk(t, tenant, f.b.user.ID, 0, alex)
	elsewhere := seedAsk(t, f.b.tenant.ID, f.b.user.ID, 0, alex)

	purged, err := purge.Retention(ctx, db.Owner, store, time.Now(), purge.DefaultPeriods)
	if err != nil {
		t.Fatal(err)
	}
	if purged.Suggestions != 1 {
		t.Errorf("retention removed %d, want 1", purged.Suggestions)
	}
	erased, err := purge.Erase(ctx, db.Owner, store, testErasureKey, tenant, alex, "Ticket 9")
	if err != nil {
		t.Fatal(err)
	}
	if erased.Suggestions != 2 {
		t.Errorf("erasing removed %d, want 2", erased.Suggestions)
	}
	for _, table := range []string{"ask_conversations WHERE id", "ask_messages WHERE conversation_id", "ask_plan_items WHERE conversation_id"} {
		var n, all int
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM "+table+" = ANY($1)", []uuid.UUID{kept, elsewhere}).Scan(&n); err != nil {
			t.Fatal(err)
		}
		name, _, _ := strings.Cut(table, " ")
		if err := db.Superuser.QueryRow(ctx, "SELECT count(*) FROM "+name+" WHERE tenant_id = ANY($1)", []uuid.UUID{tenant, f.b.tenant.ID}).Scan(&all); err != nil {
			t.Fatal(err)
		}
		if n != 2 || all != 2 {
			t.Errorf("%s: kept %d of 2, %d rows in all", name, n, all)
		}
	}
}
