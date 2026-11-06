package discovery

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresAssemblyDrafts struct{ DB *pgxpool.Pool }

func (s PostgresAssemblyDrafts) Create(ctx context.Context, user, id uuid.UUID, payload []byte) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO discovery_review_drafts (id,user_id,assembly_version,payload)
		VALUES ($1,$2,$3,$4::jsonb)`, id, user, AssemblyVersion, payload)
	return diagnostics.At(err)
}

func (s PostgresAssemblyDrafts) Get(ctx context.Context, user, id uuid.UUID) ([]byte, error) {
	var payload []byte
	var version string
	err := s.DB.QueryRow(ctx, `SELECT payload,assembly_version FROM discovery_review_drafts
		WHERE id=$1 AND user_id=$2`, id, user).Scan(&payload, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrAssemblyDraftNotFound
	}
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if version != AssemblyVersion {
		return nil, ErrAssemblyDraftRequiresReview
	}
	return payload, nil
}

// List never fetches the payload. A saved Person or alias is never exposed
// by a listing; only a later Open can return private reviewed content.
func (s PostgresAssemblyDrafts) List(ctx context.Context, user uuid.UUID, before *time.Time, beforeID uuid.UUID, limit int) ([]AssemblyDraftSummary, error) {
	rows, err := s.DB.Query(ctx, `SELECT id,created_at FROM discovery_review_drafts
		WHERE user_id=$1 AND ($2::timestamptz IS NULL OR (created_at,id)<($2::timestamptz,$3::uuid))
		ORDER BY created_at DESC,id DESC LIMIT $4`, user, before, beforeID, limit)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []AssemblyDraftSummary{}
	for rows.Next() {
		var item AssemblyDraftSummary
		if err := rows.Scan(&item.ID, &item.CreatedAt); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, diagnostics.At(err)
	}
	return result, nil
}

func (s PostgresAssemblyDrafts) Delete(ctx context.Context, user, id uuid.UUID) (bool, error) {
	result, err := s.DB.Exec(ctx, `DELETE FROM discovery_review_drafts WHERE id=$1 AND user_id=$2`, id, user)
	if err != nil {
		return false, diagnostics.At(err)
	}
	return result.RowsAffected() == 1, nil
}
