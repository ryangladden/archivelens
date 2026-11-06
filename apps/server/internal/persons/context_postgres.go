package persons

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

func (s *PostgresStore) SetSelf(ctx context.Context, userID, personID uuid.UUID) error {
	var selected uuid.UUID
	err := s.db.QueryRow(ctx, `INSERT INTO user_self_persons (user_id,person_id)
        SELECT $1,$2 WHERE EXISTS (SELECT 1 FROM person_permissions WHERE user_id=$1 AND person_id=$2)
          AND NOT EXISTS (SELECT 1 FROM user_person_relationships WHERE user_id=$1 AND person_id=$2)
        ON CONFLICT (user_id) DO UPDATE SET person_id=excluded.person_id,updated_at=now()
        RETURNING person_id`, userID, personID).Scan(&selected)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalid
	}
	return diagnostics.At(err)
}

func (s *PostgresStore) ClearSelf(ctx context.Context, userID, personID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM user_self_persons WHERE user_id=$1 AND person_id=$2`, userID, personID)
	return diagnostics.At(err)
}

func (s *PostgresStore) SetRelationshipToYou(ctx context.Context, userID, personID uuid.UUID, relationship string) error {
	if relationship == "" {
		_, err := s.db.Exec(ctx, `DELETE FROM user_person_relationships WHERE user_id=$1 AND person_id=$2`, userID, personID)
		return diagnostics.At(err)
	}
	var saved string
	err := s.db.QueryRow(ctx, `INSERT INTO user_person_relationships (user_id,person_id,relationship)
        SELECT $1,$2,$3 WHERE EXISTS (SELECT 1 FROM person_permissions WHERE user_id=$1 AND person_id=$2)
          AND NOT EXISTS (SELECT 1 FROM user_self_persons WHERE user_id=$1 AND person_id=$2)
        ON CONFLICT (user_id,person_id) DO UPDATE SET relationship=excluded.relationship
        RETURNING relationship`, userID, personID, relationship).Scan(&saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalid
	}
	return diagnostics.At(err)
}
