package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/contacts/contactsdb"
)

// The functions in this file are for package exports, which writes people
// to a spreadsheet inside its own transaction. They run in a transaction
// from database.WithTenant; the caller has checked the permission.

// ExportFields returns the tenant's live custom fields in the order they
// were made, for an export's columns.
func ExportFields(ctx context.Context, tx pgx.Tx) ([]FieldDef, error) {
	rows, err := contactsdb.New(tx).ListFields(ctx, contactsdb.ListFieldsParams{After: uuid.Nil, PageSize: MaxFields})
	if err != nil {
		return nil, fmt.Errorf("contacts: reading fields: %w", err)
	}
	out := make([]FieldDef, len(rows))
	for i, row := range rows {
		out[i] = FieldDef{ID: row.ID, Label: row.Label, Kind: FieldKind(row.Kind), Options: row.Options}
	}
	return out, nil
}

// EachPerson calls fn with the people the list listID matches now, or
// with everyone when listID is uuid.Nil, batch people at a time, in the
// people list's order. A list that does not exist or has been deleted is
// ErrNotFound. An error from fn stops the walk and is returned as it is.
func EachPerson(ctx context.Context, tx pgx.Tx, listID uuid.UUID, batch int, fn func([]Person) error) error {
	return eachPersonRow(ctx, tx, listID, batch, func(q *contactsdb.Queries, rows []contactsdb.Person) error {
		people, err := load(ctx, q, rows)
		if err != nil {
			return fmt.Errorf("contacts: loading people: %w", err)
		}
		ids := make([]uuid.UUID, len(people))
		for i, p := range people {
			ids[i] = p.ID
		}
		links, err := q.ListOrganisationsOf(ctx, ids)
		if err != nil {
			return fmt.Errorf("contacts: loading organisations: %w", err)
		}
		byPerson := map[uuid.UUID][]PersonOrganisation{}
		for _, l := range links {
			byPerson[l.PersonID] = append(byPerson[l.PersonID], PersonOrganisation{ID: l.ID, OrganisationID: l.OrganisationID, OrganisationName: l.Name, Role: l.Role})
		}
		for i := range people {
			people[i].Organisations = byPerson[people[i].ID]
		}
		return fn(people)
	})
}

// eachPersonRow walks the people the list listID matches now (everyone
// when it is uuid.Nil), batch rows at a time, in the people list's order,
// for EachPerson and EachEmailable: both choose people by this one walk.
func eachPersonRow(ctx context.Context, tx pgx.Tx, listID uuid.UUID, batch int, fn func(*contactsdb.Queries, []contactsdb.Person) error) error {
	if batch < 1 || batch > 10000 {
		return fmt.Errorf("contacts: batch of %d people", batch)
	}
	q := contactsdb.New(tx)
	var params contactsdb.ListPeopleParams
	if listID != uuid.Nil {
		row, err := q.GetList(ctx, listID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		var f ListFilter
		if err := json.Unmarshal(row.Filter, &f); err != nil {
			return fmt.Errorf("contacts: reading list %s: %w", listID, err)
		}
		if params, err = filterParams(f); err != nil {
			return err
		}
	}
	params.PageSize = int32(batch) //nolint:gosec // checked above
	for {
		rows, err := q.ListPeople(ctx, params)
		if err != nil {
			return fmt.Errorf("contacts: listing people: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		if err := fn(q, rows); err != nil {
			return err
		}
		if len(rows) < batch {
			return nil
		}
		params.After = rows[len(rows)-1].ID
	}
}

// LiveList reports whether listID is a list of the tenant that has not
// been deleted.
func LiveList(ctx context.Context, tx pgx.Tx, listID uuid.UUID) (bool, error) {
	_, err := contactsdb.New(tx).GetList(ctx, listID)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("contacts: reading list %s: %w", listID, err)
	}
}
