package discovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

type PostgresStructuredCandidates struct{ DB *pgxpool.Pool }

// FindStructuredCandidates builds two independently bounded pools from
// authorized, uploaded visual documents. General alternatives exclude *all*
// preferred IDs in SQL, not just the preferred top-k, before their own limit.
// This is intentionally not a public search endpoint or a score.
func (s PostgresStructuredCandidates) FindStructuredCandidates(ctx context.Context, user uuid.UUID, query StructuredCandidateQuery) (CandidateSelection[uuid.UUID], error) {
	if user == uuid.Nil || query.validate() != nil {
		return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
	}
	if s.DB == nil {
		return CandidateSelection[uuid.UUID]{}, ErrStructuredEvidenceUnavailable
	}
	hasAuthor := query.AuthorID != uuid.Nil || len(query.authorTerms()) > 0
	hasID := query.AuthorID != uuid.Nil
	hasRelation := len(query.authorTerms()) > 0
	hasMention := query.MentionID != uuid.Nil || len(query.mentionUserTerms()) > 0 || len(query.mentionAuthorTerms()) > 0
	hard, before, after, _ := structuredHardDateBounds(query.Date) // validated above
	rows, err := s.DB.Query(ctx, `WITH selected_author AS (
        SELECT p.id FROM persons p JOIN person_permissions permission ON permission.person_id=p.id AND permission.user_id=$1
        WHERE p.id=$3::uuid AND (lower(concat_ws(' ',p.first_name,p.last_name))=lower($20::text)
          OR lower(p.first_name)=lower($20::text) OR lower(p.last_name)=lower($20::text)
          OR EXISTS (SELECT 1 FROM person_aliases alias WHERE alias.user_id=$1 AND alias.person_id=p.id AND lower(alias.alias)=lower($20::text)))
    ), selected_mention AS (
        SELECT p.id FROM persons p JOIN person_permissions permission ON permission.person_id=p.id AND permission.user_id=$1
        WHERE p.id=$10::uuid AND (lower(concat_ws(' ',p.first_name,p.last_name))=lower($21::text)
          OR lower(p.first_name)=lower($21::text) OR lower(p.last_name)=lower($21::text)
          OR EXISTS (SELECT 1 FROM person_aliases alias WHERE alias.user_id=$1 AND alias.person_id=p.id AND lower(alias.alias)=lower($21::text)))
    ), eligible AS (
        SELECT d.id,d.updated_at,
          ($2::boolean AND EXISTS (
            SELECT 1 FROM persons_documents author_assoc
            JOIN person_permissions author_access ON author_access.person_id=author_assoc.person_id AND author_access.user_id=$1
            WHERE author_assoc.document_id=d.id AND author_assoc.role='author'
              AND (NOT $4::boolean OR author_assoc.person_id IN (SELECT id FROM selected_author))
              AND (NOT $5::boolean OR EXISTS (
                SELECT 1 FROM user_person_relationships direct
                WHERE direct.user_id=$1 AND direct.person_id=author_assoc.person_id
                  AND direct.relationship::text=ANY($6::text[])
              ) OR (NOT EXISTS (SELECT 1 FROM user_person_relationships direct
                    WHERE direct.user_id=$1 AND direct.person_id=author_assoc.person_id)
                AND EXISTS (
                  SELECT 1 FROM user_self_persons self
                  JOIN person_permissions self_access ON self_access.person_id=self.person_id AND self_access.user_id=$1
                  JOIN person_person_relationships edge ON edge.from_person_id=self.person_id
                    AND edge.to_person_id=author_assoc.person_id AND edge.relationship::text=ANY($6::text[])
                  WHERE self.user_id=$1
                )))
          )) AS preferred,
          ((d.document_type::text=ANY($7::text[])) OR
            ($8::boolean AND EXISTS (
              SELECT 1 FROM persons_documents mention_assoc
              JOIN person_permissions mention_access ON mention_access.person_id=mention_assoc.person_id AND mention_access.user_id=$1
              WHERE mention_assoc.document_id=d.id AND mention_assoc.role='mention'
                AND (NOT $9::boolean OR mention_assoc.person_id IN (SELECT id FROM selected_mention))
                AND (NOT $11::boolean OR EXISTS (
                    SELECT 1 FROM user_person_relationships direct
                    WHERE direct.user_id=$1 AND direct.person_id=mention_assoc.person_id
                      AND direct.relationship::text=ANY($12::text[])
                ) OR (NOT EXISTS (SELECT 1 FROM user_person_relationships direct
                      WHERE direct.user_id=$1 AND direct.person_id=mention_assoc.person_id)
                  AND EXISTS (
                    SELECT 1 FROM user_self_persons self
                    JOIN person_permissions self_access ON self_access.person_id=self.person_id AND self_access.user_id=$1
                    JOIN person_person_relationships to_user ON to_user.from_person_id=self.person_id
                      AND to_user.to_person_id=mention_assoc.person_id AND to_user.relationship::text=ANY($12::text[])
                    WHERE self.user_id=$1
                )))
                AND (NOT $13::boolean OR EXISTS (
                    SELECT 1 FROM persons_documents author_assoc
                    JOIN person_permissions author_access ON author_access.person_id=author_assoc.person_id AND author_access.user_id=$1
                    JOIN person_person_relationships to_author ON to_author.from_person_id=author_assoc.person_id
                      AND to_author.to_person_id=mention_assoc.person_id AND to_author.relationship::text=ANY($14::text[])
                    WHERE author_assoc.document_id=d.id AND author_assoc.role='author'
                      AND (NOT $4::boolean OR author_assoc.person_id IN (SELECT id FROM selected_author))
                ))
            )) OR $16::boolean) AS general
        FROM documents d JOIN document_permissions doc_access ON doc_access.document_id=d.id AND doc_access.user_id=$1
        WHERE d.upload_state='uploaded' AND d.medium='visual'
          AND (NOT $17::boolean OR (d.document_date IS NOT NULL
            AND ($18::date IS NULL OR (CASE WHEN d.document_date_precision='year'
                THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) < $18::date)
            AND ($19::date IS NULL OR d.document_date > $19::date)))
    ), preferred_pool AS (
        SELECT id,updated_at FROM eligible WHERE preferred ORDER BY updated_at DESC,id DESC LIMIT $15
    ), general_pool AS (
        SELECT id,updated_at FROM eligible WHERE general AND NOT preferred ORDER BY updated_at DESC,id DESC LIMIT $15
    )
    SELECT id,source FROM (
        SELECT id,updated_at,'preferred'::text AS source FROM preferred_pool
        UNION ALL SELECT id,updated_at,'general'::text FROM general_pool
    ) pools ORDER BY source DESC,updated_at DESC,id DESC`, user, hasAuthor, query.AuthorID, hasID, hasRelation, candidateRelationshipOptionsFor(query.authorTerms()),
		query.selectedDocumentTypes(), hasMention, query.MentionID != uuid.Nil, query.MentionID,
		len(query.mentionUserTerms()) > 0, candidateRelationshipOptionsFor(query.mentionUserTerms()),
		len(query.mentionAuthorTerms()) > 0, candidateRelationshipOptionsFor(query.mentionAuthorTerms()), MaxStructuredDocuments+1,
		query.Date != nil, hard, before, after, query.AuthorName, query.MentionName)
	if err != nil {
		return CandidateSelection[uuid.UUID]{}, diagnostics.At(err)
	}
	preferred, general := []uuid.UUID{}, []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		var source string
		if err := rows.Scan(&id, &source); err != nil {
			rows.Close()
			return CandidateSelection[uuid.UUID]{}, diagnostics.At(err)
		}
		switch source {
		case "preferred":
			preferred = append(preferred, id)
		case "general":
			general = append(general, id)
		default:
			rows.Close()
			return CandidateSelection[uuid.UUID]{}, ErrInvalidCandidate
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return CandidateSelection[uuid.UUID]{}, diagnostics.At(err)
	}
	return SelectStructuredCandidates(preferred, general, len(preferred) > MaxStructuredDocuments, len(general) > MaxStructuredDocuments)
}
