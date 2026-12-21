package cases

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Writ-HQ/writ/api/internal/cases/casesdb"
)

// The purge tool's functions. They delete for good and run only inside
// database.WithPurge.

// PurgeCasesOf deletes the people's cases, with their notes, history,
// email and documents, and says how many cases and which documents' files to delete
// from the store once the transaction commits.
func PurgeCasesOf(ctx context.Context, tx pgx.Tx, personIDs []uuid.UUID) (int64, []string, error) {
	ids, err := casesdb.New(tx).PurgeCaseIDsOfPeople(ctx, personIDs)
	if err != nil {
		return 0, nil, err
	}
	return purgeCases(ctx, tx, ids)
}

// PurgeDeletedCases deletes the cases deleted before a time, with their
// notes, history and documents, and says how many and which documents'
// files to delete.
func PurgeDeletedCases(ctx context.Context, tx pgx.Tx, before time.Time) (int64, []string, error) {
	ids, err := casesdb.New(tx).PurgeCaseIDsDeletedBefore(ctx, &before)
	if err != nil {
		return 0, nil, err
	}
	return purgeCases(ctx, tx, ids)
}

// PurgeOldDocuments deletes the documents deleted before deletedBefore,
// and every document of a case closed before closedBefore (decision
// 0036), and returns their files' keys.
func PurgeOldDocuments(ctx context.Context, tx pgx.Tx, deletedBefore, closedBefore time.Time) ([]string, error) {
	return casesdb.New(tx).PurgeOldCaseDocuments(ctx, casesdb.PurgeOldCaseDocumentsParams{
		DeletedBefore: &deletedBefore, ClosedBefore: &closedBefore,
	})
}

// PurgeOldEmails deletes forwarded email deleted before deletedBefore,
// and email never filed that arrived before unfiledBefore (decision
// 0037), and says how many and which files to delete.
func PurgeOldEmails(ctx context.Context, tx pgx.Tx, deletedBefore, unfiledBefore time.Time) (int64, []string, error) {
	got, err := casesdb.New(tx).PurgeOldCaseEmails(ctx, casesdb.PurgeOldCaseEmailsParams{
		DeletedBefore: &deletedBefore, UnfiledBefore: unfiledBefore,
	})
	if err != nil {
		return 0, nil, err
	}
	var keys []string
	for _, k := range got {
		if k != nil {
			keys = append(keys, *k)
		}
	}
	return int64(len(got)), keys, nil
}

func purgeCases(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (int64, []string, error) {
	if len(ids) == 0 {
		return 0, nil, nil
	}
	q := casesdb.New(tx)
	keys, err := q.PurgeCaseDocuments(ctx, ids)
	if err != nil {
		return 0, nil, err
	}
	if _, err := q.PurgeCaseEmails(ctx, ids); err != nil {
		return 0, nil, err
	}
	if _, err := q.PurgeCaseEvents(ctx, ids); err != nil {
		return 0, nil, err
	}
	if _, err := q.PurgeCaseNotes(ctx, ids); err != nil {
		return 0, nil, err
	}
	n, err := q.PurgeCases(ctx, ids)
	return n, keys, err
}

// PurgeDeletedAgencies deletes for good the agencies deleted before a
// time (decision 0098). Emails and case agents that named one keep
// nothing of it.
func PurgeDeletedAgencies(ctx context.Context, tx pgx.Tx, before time.Time) error {
	_, err := casesdb.New(tx).PurgeAgenciesDeletedBefore(ctx, &before)
	return err
}
