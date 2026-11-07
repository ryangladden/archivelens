package discovery

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

// MaxAutomaticPeoplePerCriterion is a DISPLAY and planning bound, not a
// permission grant. Overflow is reported and must never be read as "all".
const MaxAutomaticPeoplePerCriterion = 64

var ErrInvalidAutomaticPeople = errors.New("invalid Discovery Person expansion")

type ScopedPerson struct {
	ID        uuid.UUID
	Name      string
	MatchedBy string // first_name, last_name, full_name, private_alias, direct_relationship, self_edge
}

type ScopedPeople struct {
	People  []ScopedPerson
	Limited bool
}

type AutomaticPeopleStore interface {
	ByName(context.Context, uuid.UUID, string) (ScopedPeople, error)
	ByUserRelationship(context.Context, uuid.UUID, string) (ScopedPeople, error)
}

type PostgresAutomaticPeople struct{ DB *pgxpool.Pool }

func validAutomaticScope(user uuid.UUID, value string) bool {
	return user != uuid.Nil && validText(value, 160) && value != "" && strings.TrimSpace(value) == value
}

// ByName matches a complete canonical first, last or full name, or ONLY the
// requesting user's exact private alias. It does not guess nicknames, match
// substrings, pick one William, or disclose another user's aliases.
func (s PostgresAutomaticPeople) ByName(ctx context.Context, user uuid.UUID, name string) (ScopedPeople, error) {
	if !validAutomaticScope(user, name) {
		return ScopedPeople{}, ErrInvalidAutomaticPeople
	}
	if s.DB == nil {
		return ScopedPeople{}, ErrStructuredEvidenceUnavailable
	}
	rows, err := s.DB.Query(ctx, `SELECT p.id, concat_ws(' ',p.first_name,p.last_name),
        CASE WHEN lower(p.first_name)=lower($2) THEN 'first_name'
             WHEN lower(p.last_name)=lower($2) THEN 'last_name'
             WHEN lower(concat_ws(' ',p.first_name,p.last_name))=lower($2) THEN 'full_name'
             ELSE 'private_alias' END
        FROM persons p
        WHERE EXISTS (SELECT 1 FROM person_permissions access WHERE access.person_id=p.id AND access.user_id=$1)
          AND (lower(p.first_name)=lower($2) OR lower(p.last_name)=lower($2)
            OR lower(concat_ws(' ',p.first_name,p.last_name))=lower($2)
            OR EXISTS (SELECT 1 FROM person_aliases alias
                WHERE alias.user_id=$1 AND alias.person_id=p.id AND lower(alias.alias)=lower($2)))
        ORDER BY p.id LIMIT $3`, user, name, MaxAutomaticPeoplePerCriterion+1)
	if err != nil {
		return ScopedPeople{}, diagnostics.At(err)
	}
	return scanScopedPeople(rows)
}

// ByUserRelationship applies the same precedence shown on Person profiles:
// the user's own private relationship-to-you label wins for a Person; only
// without it may a confirmed one-hop edge from a currently permitted explicit
// self Person supply a relationship. An edge in the reverse direction cannot.
func (s PostgresAutomaticPeople) ByUserRelationship(ctx context.Context, user uuid.UUID, relationship string) (ScopedPeople, error) {
	if !validAutomaticScope(user, relationship) || len(relationship) > 80 {
		return ScopedPeople{}, ErrInvalidAutomaticPeople
	}
	options := candidateRelationshipOptionsFor([]string{relationship})
	if relationship != "family" {
		term := NormalizeRelationship(relationship, "to_user")
		if term.Status != "exact" || term.Value != relationship {
			return ScopedPeople{}, ErrInvalidAutomaticPeople
		}
	}
	if s.DB == nil {
		return ScopedPeople{}, ErrStructuredEvidenceUnavailable
	}
	rows, err := s.DB.Query(ctx, `SELECT p.id, concat_ws(' ',p.first_name,p.last_name),
        CASE WHEN EXISTS (SELECT 1 FROM user_person_relationships direct
                WHERE direct.user_id=$1 AND direct.person_id=p.id) THEN 'direct_relationship'
             ELSE 'self_edge' END
        FROM persons p
        WHERE EXISTS (SELECT 1 FROM person_permissions access WHERE access.person_id=p.id AND access.user_id=$1)
          AND (EXISTS (SELECT 1 FROM user_person_relationships direct
                    WHERE direct.user_id=$1 AND direct.person_id=p.id
                      AND direct.relationship::text=ANY($2::text[]))
            OR (NOT EXISTS (SELECT 1 FROM user_person_relationships direct
                    WHERE direct.user_id=$1 AND direct.person_id=p.id)
                AND EXISTS (SELECT 1 FROM user_self_persons self
                    JOIN person_permissions source_access ON source_access.person_id=self.person_id AND source_access.user_id=$1
                    JOIN person_person_relationships edge ON edge.from_person_id=self.person_id
                      AND edge.to_person_id=p.id AND edge.relationship::text=ANY($2::text[])
                    WHERE self.user_id=$1)))
        ORDER BY p.id LIMIT $3`, user, options, MaxAutomaticPeoplePerCriterion+1)
	if err != nil {
		return ScopedPeople{}, diagnostics.At(err)
	}
	return scanScopedPeople(rows)
}

// pgx.Rows is intentionally consumed before returning anything; errors and
// overflow never turn a truncated set into an apparently complete scope.
func scanScopedPeople(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close()
}) (ScopedPeople, error) {
	defer rows.Close()
	result := ScopedPeople{People: []ScopedPerson{}}
	for rows.Next() {
		var person ScopedPerson
		if err := rows.Scan(&person.ID, &person.Name, &person.MatchedBy); err != nil {
			return ScopedPeople{}, diagnostics.At(err)
		}
		if len(result.People) == MaxAutomaticPeoplePerCriterion {
			result.Limited = true
			continue
		}
		result.People = append(result.People, person)
	}
	if err := rows.Err(); err != nil {
		return ScopedPeople{}, diagnostics.At(err)
	}
	return result, nil
}
