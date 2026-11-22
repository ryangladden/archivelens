package discoveryquery

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/platform/diagnostics"
)

var (
	ErrNoServiceableCriteria = errors.New("Discovery query has no serviceable criteria")
	ErrCandidateLimit        = errors.New("Discovery eligible-document limit exceeded")
	ErrUnavailable           = errors.New("Discovery query unavailable")
)

type Component struct {
	Points   float64 `json:"points"`
	Possible float64 `json:"possible"`
	Status   string  `json:"status"`
}
type Card struct {
	DocumentID uuid.UUID            `json:"document_id"`
	Title      string               `json:"title"`
	Score      float64              `json:"score"`
	Components map[string]Component `json:"components"`
	SourceURL  string               `json:"source_url"`
}
type Result struct {
	ScoreVersion      string     `json:"score_version"`
	EffectiveCriteria Criteria   `json:"effective_criteria"`
	Unserved          []Unserved `json:"unserved_criteria"`
	PossiblePoints    float64    `json:"possible_points"`
	CandidateLimited  bool       `json:"candidate_limited"`
	Cards             []Card     `json:"cards"`
}
type Store struct {
	DB     *pgxpool.Pool
	Policy Policy
}

// Search scores every member of the complete bounded eligible set in one
// repeatable-read snapshot. The only pre-score limit is max+1 for overflow
// detection; a capped set returns no cards.
func (s Store) Search(ctx context.Context, user uuid.UUID, r Request, unserved []Unserved, date DateRange) (Result, error) {
	if s.DB == nil || user == uuid.Nil || s.Policy.Validate() != nil {
		return Result{}, ErrUnavailable
	}
	// v1's first infrastructure increment serves only dates and the two current
	// document types. A future audio type is validly represented but unserved.
	typeGroup := r.Criteria.DocumentType == "letter" || r.Criteria.DocumentType == "journal"
	dateGroup := date.MinStart != nil || date.MaxEnd != nil
	if !typeGroup && !dateGroup {
		return Result{}, ErrNoServiceableCriteria
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Result{}, diagnostics.At(err)
	}
	defer tx.Rollback(ctx)
	var min, max any
	if date.MinStart != nil {
		min = *date.MinStart
	}
	if date.MaxEnd != nil {
		max = *date.MaxEnd
	}
	p := s.Policy
	databaseType := r.Criteria.DocumentType
	if !typeGroup {
		databaseType = "letter"
	} // valid enum sentinel; unsupported audio is not queried
	rows, err := tx.Query(ctx, querySQL, p.Limits.MaxEligibleDocuments+1, user, typeGroup,
		databaseType, dateGroup, min, max, p.Date.NearWindowYears, p.Weights.Date, p.Weights.DocumentType, p.Limits.PageSize)
	if err != nil {
		return Result{}, diagnostics.At(err)
	}
	possible := 0.0
	if typeGroup {
		possible += p.Weights.DocumentType
	}
	if dateGroup {
		possible += p.Weights.Date
	}
	result := Result{ScoreVersion: p.ScoreVersion, EffectiveCriteria: r.Criteria,
		Unserved: append([]Unserved{}, unserved...), PossiblePoints: possible, Cards: []Card{}}
	for rows.Next() {
		var eligibleCount int
		var id uuid.UUID
		var title, statusType, statusDate string
		var datePoints, typePoints, score float64
		if err = rows.Scan(&eligibleCount, &id, &title, &statusType, &statusDate, &datePoints, &typePoints, &score); err != nil {
			break
		}
		if eligibleCount > p.Limits.MaxEligibleDocuments {
			err = ErrCandidateLimit
			break
		}
		components := map[string]Component{}
		if typeGroup {
			points := 0.0
			if statusType == "matched" {
				points = typePoints
			}
			components["document_type"] = Component{points, p.Weights.DocumentType, statusType}
		}
		if dateGroup {
			points := 0.0
			if statusDate == "in_range" {
				points = datePoints
			}
			components["date"] = Component{points, p.Weights.Date, statusDate}
		}
		result.Cards = append(result.Cards, Card{DocumentID: id, Title: title, Score: score, Components: components, SourceURL: "/documents/" + id.String()})
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		if errors.Is(err, ErrCandidateLimit) {
			return Result{}, ErrCandidateLimit
		}
		return Result{}, diagnostics.At(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return Result{}, diagnostics.At(err)
	}
	return result, nil
}

// eligible is complete unless max+1 rows are found. scored is materialized
// across that entire bounded eligible relation before ranked takes LIMIT 20.
const querySQL = `WITH eligible AS MATERIALIZED (
 SELECT d.id FROM documents d
 JOIN document_permissions dp ON dp.document_id=d.id AND dp.user_id=$2
 WHERE d.upload_state='uploaded'
 AND (($3::boolean AND d.document_type=$4)
   OR ($5::boolean AND d.document_date IS NOT NULL AND
      (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date) AND
      (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date)))
 LIMIT $1
), scored AS MATERIALIZED (
 SELECT e.id,d.title,
   CASE WHEN $3::boolean AND d.document_type=$4 THEN 'matched' WHEN $3::boolean THEN 'not_matched' ELSE 'not_requested' END AS type_status,
   CASE WHEN NOT $5::boolean THEN 'not_requested' WHEN d.document_date IS NULL THEN 'unknown'
     WHEN (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date)
      AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date) THEN 'in_range'
     WHEN (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date)
      AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date) THEN 'unknown'
     WHEN $6::date IS NOT NULL AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) < $6::date
       AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) >= $6::date-make_interval(years=>$8::int) THEN 'near'
     WHEN $7::date IS NOT NULL AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) > $7::date
       AND (CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) <= $7::date+make_interval(years=>$8::int) THEN 'near'
     ELSE 'out_of_range' END AS date_status,
   CASE WHEN $5::boolean AND ((CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,1,1) ELSE d.document_date END) >= COALESCE($6::date,'0001-01-01'::date))
      AND ((CASE WHEN d.document_date_precision='year' THEN make_date(extract(year FROM d.document_date)::int,12,31) ELSE d.document_date END) <= COALESCE($7::date,'9999-12-31'::date)) THEN $9::float8 ELSE 0::float8 END AS date_points,
   CASE WHEN $3::boolean AND d.document_type=$4 THEN $10::float8 ELSE 0::float8 END AS type_points
 FROM eligible e JOIN documents d ON d.id=e.id
), ranked AS MATERIALIZED (
 SELECT *,date_points+type_points AS total_score,count(*) OVER() AS eligible_count FROM scored
 ORDER BY total_score DESC,id ASC
 LIMIT $11::int
)
SELECT eligible_count,id,title,type_status,date_status,date_points,type_points,total_score FROM ranked ORDER BY total_score DESC,id ASC`
