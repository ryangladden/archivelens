package discovery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresStructuredEvidence struct{ DB *pgxpool.Pool }

var ErrStructuredEvidenceUnavailable = errors.New("structured evidence store unavailable")

// LoadStructuredEvidence does not accept raw text or client-supplied
// relationship evidence. It rechecks document and Person permissions inside
// every bounded query, BEFORE per-document caps. No endpoint calls it yet.
func (s PostgresStructuredEvidence) LoadStructuredEvidence(ctx context.Context, user uuid.UUID, ids []uuid.UUID) ([]StructuredEvidence, error) {
	if user == uuid.Nil || len(ids) == 0 || len(ids) > MaxStructuredDocuments {
		return nil, ErrInvalidCandidate
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return nil, ErrInvalidCandidate
		}
		seen[id] = true
	}
	if s.DB == nil {
		return nil, ErrStructuredEvidenceUnavailable
	}
	// All metadata and permitted identity/edge rows represent ONE read
	// snapshot. A later revalidation makes the window fail closed on changes.
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT d.id,d.title,d.document_type,d.document_date,coalesce(d.document_date_precision,''),d.updated_at
        FROM documents d
        JOIN document_permissions access ON access.document_id=d.id AND access.user_id=$1
        WHERE d.id=ANY($2::uuid[]) AND d.upload_state='uploaded' AND d.medium='visual'
        ORDER BY d.id LIMIT 200`, user, ids)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	result := []StructuredEvidence{}
	byID := map[uuid.UUID]int{}
	for rows.Next() {
		var item StructuredEvidence
		if err := rows.Scan(&item.DocumentID, &item.Title, &item.DocumentType, &item.DocumentDate, &item.DatePrecision, &item.UpdatedAt); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		item.People = []ConfirmedAssociation{}
		item.Edges = []ConfirmedEdge{}
		byID[item.DocumentID] = len(result)
		result = append(result, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if len(result) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, diagnostics.At(err)
		}
		return result, nil
	}
	permittedIDs := make([]uuid.UUID, 0, len(result))
	for _, item := range result {
		permittedIDs = append(permittedIDs, item.DocumentID)
	}
	rows, err = tx.Query(ctx, `WITH permitted AS (
        SELECT a.document_id,a.person_id,a.role::text AS role,concat_ws(' ',p.first_name,p.last_name) AS name
        FROM persons_documents a
        JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded' AND d.medium='visual'
        JOIN document_permissions doc_access ON doc_access.document_id=d.id AND doc_access.user_id=$1
        JOIN person_permissions person_access ON person_access.person_id=a.person_id AND person_access.user_id=$1
        JOIN persons p ON p.id=a.person_id
        WHERE a.document_id=ANY($2::uuid[])
    ), ranked AS (
        SELECT *,row_number() OVER (PARTITION BY document_id ORDER BY person_id) AS ordinal FROM permitted
    ) SELECT document_id,person_id,role,name,ordinal FROM ranked
      WHERE ordinal <= $3 ORDER BY document_id,ordinal`, user, permittedIDs, maxStructuredPeoplePerDocument+1)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	for rows.Next() {
		var docID uuid.UUID
		var person ConfirmedAssociation
		var ordinal int64
		if err := rows.Scan(&docID, &person.PersonID, &person.Role, &person.Name, &ordinal); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		if index, ok := byID[docID]; ok {
			if ordinal > maxStructuredPeoplePerDocument {
				result[index].PeopleLimited = true
			} else {
				result[index].People = append(result[index].People, person)
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	rows, err = tx.Query(ctx, `WITH permitted AS (
        SELECT a.document_id,a.person_id,a.role::text AS role
        FROM persons_documents a
        JOIN documents d ON d.id=a.document_id AND d.upload_state='uploaded' AND d.medium='visual'
        JOIN document_permissions doc_access ON doc_access.document_id=d.id AND doc_access.user_id=$1
        JOIN person_permissions person_access ON person_access.person_id=a.person_id AND person_access.user_id=$1
        WHERE a.document_id=ANY($2::uuid[])
    ), visible_edges AS (
        SELECT a.document_id,'00000000-0000-0000-0000-000000000000'::uuid AS source_id,
               a.person_id AS target_id,direct.relationship::text AS relationship,'to_user_direct'::text AS scope
        FROM permitted a
        JOIN user_person_relationships direct ON direct.user_id=$1 AND direct.person_id=a.person_id
        UNION ALL
        SELECT a.document_id,self.person_id AS source_id,a.person_id AS target_id,
               edge.relationship::text AS relationship,'to_user'::text AS scope
        FROM permitted a
        JOIN user_self_persons self ON self.user_id=$1
        JOIN person_permissions self_access ON self_access.person_id=self.person_id AND self_access.user_id=$1
        JOIN person_person_relationships edge ON edge.from_person_id=self.person_id AND edge.to_person_id=a.person_id
        WHERE NOT EXISTS (SELECT 1 FROM user_person_relationships direct
                          WHERE direct.user_id=$1 AND direct.person_id=a.person_id)
        UNION ALL
        SELECT mention.document_id,author.person_id,mention.person_id,
               edge.relationship::text,'to_author'::text
        FROM permitted mention
        JOIN permitted author ON author.document_id=mention.document_id AND author.role='author'
        JOIN person_person_relationships edge ON edge.from_person_id=author.person_id AND edge.to_person_id=mention.person_id
        WHERE mention.role='mention'
    ), ranked AS (
        SELECT *,row_number() OVER (PARTITION BY document_id ORDER BY scope,source_id,target_id) AS ordinal FROM visible_edges
    ) SELECT document_id,source_id,target_id,relationship,scope,ordinal FROM ranked
      WHERE ordinal <= $3 ORDER BY document_id,ordinal`, user, permittedIDs, maxStructuredEdgesPerDocument+1)
	if err != nil {
		return nil, diagnostics.At(err)
	}
	for rows.Next() {
		var docID uuid.UUID
		var edge ConfirmedEdge
		var ordinal int64
		if err := rows.Scan(&docID, &edge.FromPersonID, &edge.ToPersonID, &edge.Relationship, &edge.Scope, &ordinal); err != nil {
			rows.Close()
			return nil, diagnostics.At(err)
		}
		if index, ok := byID[docID]; ok {
			if ordinal > maxStructuredEdgesPerDocument {
				result[index].EdgesLimited = true
			} else {
				result[index].Edges = append(result[index].Edges, edge)
			}
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, diagnostics.At(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, diagnostics.At(err)
	}
	return result, nil
}
