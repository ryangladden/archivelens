package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresPersons struct{ DB *pgxpool.Pool }

// SelfPerson returns only the user's explicit private selection while both the
// selection and current Person read permission exist. It never guesses identity
// from an account name, alias, model output, or an unconfirmed edge.
func (s PostgresPersons) SelfPerson(ctx context.Context, userID uuid.UUID) (*PersonMatch, error) {
	var match PersonMatch
	var id uuid.UUID
	err := s.DB.QueryRow(ctx, `SELECT p.id, concat_ws(' ',p.first_name,p.last_name)
		FROM user_self_persons self
		JOIN persons p ON p.id=self.person_id
		JOIN person_permissions access ON access.person_id=p.id AND access.user_id=$1
		WHERE self.user_id=$1`, userID).Scan(&id, &match.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, diagnostics.At(err)
	}
	match.Status, match.PersonID = "resolved", &id
	return &match, nil
}

// Candidates requires a Person permission and matches only an exact canonical
// name/first name/last name or this user's private alias. Never resolve a
// substring or pick the first of multiple people as an identity decision.
// CanSelect rechecks a user-selected ID directly, without Candidates' two-row
// ambiguity cap. It never confirms an inaccessible Person or another user's
// private alias, even when the name is shared by many permitted people.
func (s PostgresPersons) CanSelect(ctx context.Context, userID uuid.UUID, name string, personID uuid.UUID) (bool, error) {
	var permitted bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM persons p
		JOIN person_permissions permission ON permission.person_id=p.id AND permission.user_id=$1
		WHERE p.id=$3 AND (lower(concat_ws(' ',p.first_name,p.last_name))=lower($2)
			OR lower(p.first_name)=lower($2) OR lower(p.last_name)=lower($2)
			OR EXISTS (SELECT 1 FROM person_aliases a
				WHERE a.user_id=$1 AND a.person_id=p.id AND lower(a.alias)=lower($2)))
	)`, userID, name, personID).Scan(&permitted)
	return permitted, diagnostics.At(err)
}

func (s PostgresPersons) Candidates(ctx context.Context, userID uuid.UUID, name string) ([]uuid.UUID, error) {
	rows, err := s.DB.Query(ctx, `SELECT p.id FROM persons p
		JOIN person_permissions permission ON permission.person_id=p.id AND permission.user_id=$1
		WHERE lower(concat_ws(' ',p.first_name,p.last_name))=lower($2)
		   OR lower(p.first_name)=lower($2) OR lower(p.last_name)=lower($2)
		   OR EXISTS (SELECT 1 FROM person_aliases a
		              WHERE a.user_id=$1 AND a.person_id=p.id AND lower(a.alias)=lower($2))
		ORDER BY p.id LIMIT 2`, userID, name)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, id)
	}
	return result, diagnostics.At(rows.Err())
}
