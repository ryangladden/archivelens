package persons

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresStore struct{ db *pgxpool.Pool }

func NewPostgresStore(db *pgxpool.Pool) *PostgresStore { return &PostgresStore{db: db} }

func (s *PostgresStore) Create(ctx context.Context, ownerID uuid.UUID, input Input) (Person, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Person{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	person := Person{ID: uuid.New()}
	err = tx.QueryRow(ctx, `
		INSERT INTO persons (id, first_name, last_name, date_of_birth, date_of_death, portrait_filename, portrait_mime_type, gender)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, first_name, last_name, date_of_birth, date_of_death, coalesce(portrait_filename,''),
			coalesce(portrait_mime_type,''), portrait_state, gender::text, created_at, updated_at`,
		person.ID, input.FirstName, input.LastName, input.DateOfBirth, input.DateOfDeath,
		nullIfEmpty(input.PortraitFilename), nullIfEmpty(input.PortraitMIMEType), input.Gender).Scan(personScan(&person)...)
	if err != nil {
		return Person{}, diagnostics.At(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO person_permissions (person_id, user_id, permission) VALUES ($1,$2,'own')`, person.ID, ownerID); err != nil {
		return Person{}, diagnostics.At(err)
	}
	if input.RelationshipToYou != "" {
		if _, err = tx.Exec(ctx, `INSERT INTO user_person_relationships (user_id,person_id,relationship) VALUES ($1,$2,$3)`, ownerID, person.ID, input.RelationshipToYou); err != nil {
			return Person{}, diagnostics.At(err)
		}
		person.RelationshipToYou = input.RelationshipToYou
	}
	if err = tx.Commit(ctx); err != nil {
		return Person{}, diagnostics.At(err)
	}
	return person, nil
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (s *PostgresStore) List(ctx context.Context, userID uuid.UUID, query string, limit, offset int) ([]Person, int, error) {
	var total int
	if err := s.db.QueryRow(ctx, `
		SELECT count(*) FROM persons p JOIN person_permissions permission ON permission.person_id=p.id
		WHERE permission.user_id=$1 AND ($2='' OR position(lower($2) in lower(concat_ws(' ',p.first_name,p.last_name))) > 0 OR EXISTS (SELECT 1 FROM person_aliases a WHERE a.user_id=$1 AND a.person_id=p.id AND position(lower($2) in lower(a.alias)) > 0))`, userID, query).Scan(&total); err != nil {
		return nil, 0, diagnostics.At(err)
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.first_name, p.last_name, p.date_of_birth, p.date_of_death,
			coalesce(p.portrait_filename,''), coalesce(p.portrait_mime_type,''), p.portrait_state, p.gender::text, p.created_at, p.updated_at
		FROM persons p JOIN person_permissions permission ON permission.person_id=p.id
		WHERE permission.user_id=$1 AND ($2='' OR position(lower($2) in lower(concat_ws(' ',p.first_name,p.last_name))) > 0 OR EXISTS (SELECT 1 FROM person_aliases a WHERE a.user_id=$1 AND a.person_id=p.id AND position(lower($2) in lower(a.alias)) > 0))
		ORDER BY p.last_name, p.first_name, p.id LIMIT $3 OFFSET $4`, userID, query, limit, offset)
	if err != nil {
		return nil, 0, diagnostics.At(err)
	}
	defer rows.Close()
	result := make([]Person, 0, limit)
	for rows.Next() {
		var person Person
		if err := rows.Scan(personScan(&person)...); err != nil {
			return nil, 0, diagnostics.At(err)
		}
		result = append(result, person)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, diagnostics.At(err)
	}
	rows.Close()
	return result, total, s.loadContext(ctx, userID, result)
}

func (s *PostgresStore) Get(ctx context.Context, userID, personID uuid.UUID) (Person, error) {
	var person Person
	err := s.db.QueryRow(ctx, `
		SELECT p.id, p.first_name, p.last_name, p.date_of_birth, p.date_of_death,
			coalesce(p.portrait_filename,''), coalesce(p.portrait_mime_type,''), p.portrait_state, p.gender::text, p.created_at, p.updated_at
		FROM persons p JOIN person_permissions permission ON permission.person_id=p.id
		WHERE p.id=$1 AND permission.user_id=$2`, personID, userID).Scan(personScan(&person)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrNotFound
	}
	if err != nil {
		return Person{}, diagnostics.At(err)
	}
	people := []Person{person}
	if err := s.loadContext(ctx, userID, people); err != nil {
		return Person{}, err
	}
	return people[0], nil
}

func (s *PostgresStore) loadContext(ctx context.Context, userID uuid.UUID, people []Person) error {
	if len(people) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(people))
	byID := make(map[uuid.UUID]int, len(people))
	for i, person := range people {
		ids[i] = person.ID
		byID[person.ID] = i
	}
	rows, err := s.db.Query(ctx, `SELECT p.id, coalesce(r.relationship,''),
		coalesce((SELECT array_agg(a.alias ORDER BY a.alias) FROM person_aliases a WHERE a.user_id=$1 AND a.person_id=p.id), ARRAY[]::text[]),
		coalesce(edge.relationship::text,''), coalesce(self_access.person_id=p.id,false)
		FROM persons p JOIN person_permissions permission ON permission.person_id=p.id AND permission.user_id=$1
		LEFT JOIN user_person_relationships r ON r.person_id=p.id AND r.user_id=$1
		LEFT JOIN user_self_persons self ON self.user_id=$1
		LEFT JOIN person_permissions self_access ON self_access.person_id=self.person_id AND self_access.user_id=$1
		LEFT JOIN person_person_relationships edge ON edge.from_person_id=self_access.person_id AND edge.to_person_id=p.id
		WHERE p.id = ANY($2::uuid[])`, userID, ids)
	if err != nil {
		return diagnostics.At(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var relationship string
		var aliases []string
		var derived string
		var isSelf bool
		if err := rows.Scan(&id, &relationship, &aliases, &derived, &isSelf); err != nil {
			return diagnostics.At(err)
		}
		if i, ok := byID[id]; ok {
			people[i].RelationshipToYou = relationship
			people[i].DerivedRelationshipToYou = derived
			people[i].IsSelf = isSelf
			people[i].Aliases = aliases
		}
	}
	return diagnostics.At(rows.Err())
}

func (s *PostgresStore) Update(ctx context.Context, userID, personID uuid.UUID, input Input) (Person, error) {
	var person Person
	err := s.db.QueryRow(ctx, `
		UPDATE persons p SET first_name=$3, last_name=$4, date_of_birth=$5, date_of_death=$6, gender=$7::person_gender, updated_at=now()
		FROM person_permissions permission
		WHERE p.id=$1 AND permission.person_id=p.id AND permission.user_id=$2 AND permission.permission IN ('edit','share','own')
		RETURNING p.id, p.first_name, p.last_name, p.date_of_birth, p.date_of_death,
			coalesce(p.portrait_filename,''), coalesce(p.portrait_mime_type,''), p.portrait_state, p.gender::text, p.created_at, p.updated_at`,
		personID, userID, input.FirstName, input.LastName, input.DateOfBirth, input.DateOfDeath, input.Gender).Scan(personScan(&person)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Person{}, ErrNotFound
	}
	return person, diagnostics.At(err)
}

func (s *PostgresStore) Delete(ctx context.Context, userID, personID uuid.UUID) error {
	result, err := s.db.Exec(ctx, `DELETE FROM persons p USING person_permissions permission WHERE p.id=$1 AND permission.person_id=p.id AND permission.user_id=$2 AND permission.permission='own'`, personID, userID)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CanEdit reads current permissions without mutating portrait state. Visibility
// is checked separately before this query at the report boundary.
func (s *PostgresStore) CanEdit(ctx context.Context, userID, personID uuid.UUID) (bool, error) {
	var allowed bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$2 AND permission IN ('edit','share','own'))`, personID, userID).Scan(&allowed)
	return allowed, diagnostics.At(err)
}

func (s *PostgresStore) PreparePortrait(ctx context.Context, userID, personID uuid.UUID, key string) error {
	result, err := s.db.Exec(ctx, `
		UPDATE persons p SET portrait_object_key=$3, portrait_state='pending', updated_at=now()
		FROM person_permissions permission
		WHERE p.id=$1 AND permission.person_id=p.id AND permission.user_id=$2 AND permission.permission IN ('edit','share','own')`, personID, userID, key)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) CancelPortrait(ctx context.Context, userID, personID uuid.UUID) (Person, error) {
	var person Person
	err := s.db.QueryRow(ctx, `
		UPDATE persons p SET portrait_filename=NULL, portrait_mime_type=NULL, portrait_object_key=NULL,
			portrait_state='created', updated_at=now()
		FROM person_permissions permission
		WHERE p.id=$1 AND permission.person_id=p.id AND permission.user_id=$2
			AND permission.permission IN ('edit','share','own') AND p.portrait_state <> 'available'
		RETURNING p.id, p.first_name, p.last_name, p.date_of_birth, p.date_of_death,
			coalesce(p.portrait_filename,''), coalesce(p.portrait_mime_type,''), p.portrait_state,
			p.gender::text, p.created_at, p.updated_at`, personID, userID).Scan(personScan(&person)...)
	if errors.Is(err, pgx.ErrNoRows) {
		// Completion may have succeeded even if the browser lost its response.
		// Return that portrait without deleting it or granting read-only users a write result.
		err = s.db.QueryRow(ctx, `
			SELECT p.id, p.first_name, p.last_name, p.date_of_birth, p.date_of_death,
				coalesce(p.portrait_filename,''), coalesce(p.portrait_mime_type,''), p.portrait_state,
				p.gender::text, p.created_at, p.updated_at
			FROM persons p JOIN person_permissions permission ON permission.person_id=p.id
			WHERE p.id=$1 AND permission.user_id=$2 AND permission.permission IN ('edit','share','own')
				AND p.portrait_state='available'`, personID, userID).Scan(personScan(&person)...)
		if errors.Is(err, pgx.ErrNoRows) {
			return Person{}, ErrNotFound
		}
	}
	return person, diagnostics.At(err)
}

func (s *PostgresStore) PortraitObjectKey(ctx context.Context, userID, personID uuid.UUID, availableOnly bool) (string, error) {
	var key string
	err := s.db.QueryRow(ctx, `
		SELECT p.portrait_object_key FROM persons p JOIN person_permissions permission ON permission.person_id=p.id
		WHERE p.id=$1 AND permission.user_id=$2 AND p.portrait_object_key IS NOT NULL
			AND (NOT $3 OR p.portrait_state='available')`, personID, userID, availableOnly).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return key, diagnostics.At(err)
}

func (s *PostgresStore) CompletePortrait(ctx context.Context, userID, personID uuid.UUID) error {
	result, err := s.db.Exec(ctx, `
		UPDATE persons p SET portrait_state='available', updated_at=now() FROM person_permissions permission
		WHERE p.id=$1 AND permission.person_id=p.id AND permission.user_id=$2
			AND permission.permission IN ('edit','share','own') AND p.portrait_state='pending'`, personID, userID)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) AssociateDocument(ctx context.Context, userID, personID, documentID uuid.UUID, role string) error {
	result, err := s.db.Exec(ctx, `
		INSERT INTO persons_documents (person_id, document_id, role)
		SELECT $1,$2,$4::person_document_role
		WHERE EXISTS (SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$3 AND permission IN ('edit','share','own'))
		  AND EXISTS (SELECT 1 FROM document_permissions WHERE document_id=$2 AND user_id=$3 AND permission IN ('edit','share','own'))
		ON CONFLICT (person_id, document_id) DO UPDATE SET role=EXCLUDED.role, updated_at=now()`, personID, documentID, userID, role)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrForbidden
	}
	return nil
}

func (s *PostgresStore) RemoveDocument(ctx context.Context, userID, personID, documentID uuid.UUID) error {
	result, err := s.db.Exec(ctx, `
		DELETE FROM persons_documents association USING person_permissions person_access, document_permissions document_access
		WHERE association.person_id=$1 AND association.document_id=$2
			AND person_access.person_id=association.person_id AND person_access.user_id=$3 AND person_access.permission IN ('edit','share','own')
			AND document_access.document_id=association.document_id AND document_access.user_id=$3 AND document_access.permission IN ('edit','share','own')`, personID, documentID, userID)
	if err != nil {
		return diagnostics.At(err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) ListDocuments(ctx context.Context, userID, personID uuid.UUID) ([]DocumentAssociation, error) {
	var visible bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$2)`, personID, userID).Scan(&visible); err != nil {
		return nil, diagnostics.At(err)
	}
	if !visible {
		return nil, ErrNotFound
	}
	rows, err := s.db.Query(ctx, `
		SELECT d.id, d.title, association.role::text,
			count(reference.id),
			COALESCE(jsonb_agg(jsonb_build_object(
				'id',reference.id,
				'span_id',reference.span_id,
				'page_number',COALESCE((SELECT min(page.page_number) FROM page_spans page_span JOIN pages page ON page.id=page_span.page_id WHERE page_span.span_id=reference.span_id),1),
				'text',reference.suggested_text,
				'excerpt',substring(COALESCE(normalized.reviewed_content,normalized.normalized_content) FROM GREATEST(reference.content_offset-48,0)+1 FOR reference.content_length+96),
				'content_offset',reference.content_offset
			) ORDER BY reference.content_offset) FILTER (WHERE reference.id IS NOT NULL), '[]'::jsonb)
		FROM persons_documents association
		JOIN documents d ON d.id=association.document_id
		JOIN document_permissions access ON access.document_id=d.id
		LEFT JOIN document_suggestions reference ON reference.person_id=association.person_id
			AND reference.document_id=association.document_id AND reference.suggestion_type='person' AND reference.state='accepted'
			AND reference.normalization_version_id=(SELECT id FROM normalization_versions WHERE document_id=d.id AND status='succeeded' ORDER BY updated_at DESC LIMIT 1)
		LEFT JOIN span_normalizations normalized ON normalized.normalization_version_id=reference.normalization_version_id AND normalized.span_id=reference.span_id
		WHERE association.person_id=$1 AND access.user_id=$2
		GROUP BY d.id,association.role ORDER BY d.created_at DESC`, personID, userID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []DocumentAssociation{}
	for rows.Next() {
		var item DocumentAssociation
		var mentionsJSON []byte
		if err := rows.Scan(&item.DocumentID, &item.Title, &item.Role, &item.MentionCount, &mentionsJSON); err != nil {
			return nil, diagnostics.At(err)
		}
		if err := json.Unmarshal(mentionsJSON, &item.Mentions); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	return result, diagnostics.At(rows.Err())
}

func (s *PostgresStore) ListRelationships(ctx context.Context, userID, personID uuid.UUID) ([]Relationship, error) {
	rows, err := s.db.Query(ctx, `
		SELECT r.id, r.relationship_group_id, p.id, p.first_name, p.last_name, p.gender::text, p.portrait_state, r.relationship::text, r.created_at
		FROM person_person_relationships r
		JOIN persons p ON p.id = r.to_person_id
		JOIN person_permissions source_access ON source_access.person_id = r.from_person_id AND source_access.user_id = $2
		JOIN person_permissions target_access ON target_access.person_id = r.to_person_id AND target_access.user_id = $2
		WHERE r.from_person_id = $1
		ORDER BY p.last_name, p.first_name, r.id`, personID, userID)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer rows.Close()
	result := []Relationship{}
	for rows.Next() {
		var item Relationship
		if err := rows.Scan(&item.ID, &item.GroupID, &item.PersonID, &item.FirstName, &item.LastName, &item.Gender, &item.PortraitState, &item.Relationship, &item.CreatedAt); err != nil {
			return nil, diagnostics.At(err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, diagnostics.At(err)
	}
	if len(result) == 0 {
		var accessible bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM person_permissions WHERE person_id=$1 AND user_id=$2)`, personID, userID).Scan(&accessible); err != nil {
			return nil, diagnostics.At(err)
		}
		if !accessible {
			return nil, ErrNotFound
		}
	}
	return result, nil
}

func (s *PostgresStore) CreateRelationship(ctx context.Context, userID, fromID, toID uuid.UUID, relationship, inverse string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var allowed int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM person_permissions WHERE user_id=$1 AND person_id = ANY($2::uuid[]) AND permission IN ('edit','share','own')`, userID, []uuid.UUID{fromID, toID}).Scan(&allowed); err != nil {
		return diagnostics.At(err)
	}
	if allowed != 2 {
		return ErrForbidden
	}
	groupID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO person_person_relationships (id, relationship_group_id, from_person_id, to_person_id, relationship, inverse_relationship)
		VALUES ($1,$2,$3,$4,$5::person_relationship_type,$6::person_relationship_type),
		       ($7,$2,$4,$3,$6::person_relationship_type,$5::person_relationship_type)
		ON CONFLICT (from_person_id,to_person_id) DO UPDATE SET relationship=EXCLUDED.relationship, inverse_relationship=EXCLUDED.inverse_relationship, relationship_group_id=EXCLUDED.relationship_group_id, updated_at=now()`,
		uuid.New(), groupID, fromID, toID, relationship, inverse, uuid.New())
	if err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}

func (s *PostgresStore) DeleteRelationship(ctx context.Context, userID, personID, relationshipID uuid.UUID) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var groupID uuid.UUID
	var fromID, toID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT relationship_group_id, from_person_id, to_person_id FROM person_person_relationships WHERE id=$1 AND from_person_id=$2 FOR UPDATE`, relationshipID, personID).Scan(&groupID, &fromID, &toID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return diagnostics.At(err)
	}
	var allowed int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM person_permissions WHERE user_id=$1 AND person_id = ANY($2::uuid[]) AND permission IN ('edit','share','own')`, userID, []uuid.UUID{fromID, toID}).Scan(&allowed); err != nil {
		return diagnostics.At(err)
	}
	if allowed != 2 {
		return ErrForbidden
	}
	if _, err := tx.Exec(ctx, `DELETE FROM person_person_relationships WHERE relationship_group_id=$1`, groupID); err != nil {
		return diagnostics.At(err)
	}
	return diagnostics.At(tx.Commit(ctx))
}

func personScan(person *Person) []any {
	return []any{&person.ID, &person.FirstName, &person.LastName, &person.DateOfBirth, &person.DateOfDeath, &person.PortraitFilename, &person.PortraitMIMEType, &person.PortraitState, &person.Gender, &person.CreatedAt, &person.UpdatedAt}
}
