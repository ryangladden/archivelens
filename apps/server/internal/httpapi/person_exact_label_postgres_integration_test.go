package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
)

func addExactPersonDocument(t *testing.T, ctx context.Context, db *pgxpool.Pool, doc, owner, person uuid.UUID, role string) uuid.UUID {
	t.Helper()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal("isolated classified fixture", err)
		}
	}
	run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,'A checked source','letter','visual','source.pdf','application/pdf','uploaded')`, doc)
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, doc, owner)
	run(`INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,$3)`, person, doc, role)
	artifact, trans, norm, segRun, classified, segment, first, last, recovered, pageInside, pageOutside := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	run(`INSERT INTO artifacts(id,document_id,kind,object_key,state,page_number) VALUES ($1,$2,'original',$3,'available',1)`, artifact, doc, "isolated/"+doc.String())
	kinds := []string{"transcription", "normalization", "segmentation", "classification"}
	jobs := make([]uuid.UUID, 4)
	attempts := make([]uuid.UUID, 4)
	for i, kind := range kinds {
		jobs[i], attempts[i] = uuid.New(), uuid.New()
		run(`INSERT INTO jobs(id,document_id,job_type,state) VALUES ($1,$2,$3,'succeeded')`, jobs[i], doc, kind)
		run(`INSERT INTO job_attempts(id,job_id,attempt_number,state) VALUES ($1,$2,1,'succeeded')`, attempts[i], jobs[i])
	}
	run(`INSERT INTO transcription_versions(id,document_id,source_artifact_id,job_id,attempt_id,method,provider_type,model,model_version,configuration_version,status,expected_span_count) VALUES ($1,$2,$3,$4,$5,'pdfium','pdfium','pdfium','test','test','succeeded',2)`, trans, doc, artifact, jobs[0], attempts[0])
	run(`INSERT INTO pages(id,document_id,page_number) VALUES ($1,$2,2),($3,$2,9)`, pageInside, doc, pageOutside)
	run(`INSERT INTO document_spans(id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content) VALUES ($1,$3,0,0,'text_block','Outside','Outside'),($2,$3,1,1,'text_block','Second line','Second line')`, first, last, trans)
	run(`INSERT INTO page_spans(page_id,span_id,ordinal_on_page) VALUES ($1,$2,0),($3,$4,0)`, pageOutside, first, pageInside, last)
	line := uuid.New()
	run(`INSERT INTO document_recovered_lines(id,document_id,page_number,polygon,content,reading_order,created_by) VALUES ($1,$2,2,'{}','Recovered line',0.5,$3)`, line, doc, owner)
	run(`INSERT INTO document_spans(id,transcription_version_id,ordinal,reading_order,span_type,original_transcription,content,recovered_line_id) VALUES ($1,$2,2,0.5,'visual_line','Recovered line','Recovered line',$3)`, recovered, trans, line)
	run(`INSERT INTO page_spans(page_id,span_id,ordinal_on_page) VALUES ($1,$2,1)`, pageInside, recovered)
	run(`INSERT INTO normalization_versions(id,document_id,transcription_version_id,job_id,attempt_id,provider_type,model,model_version,configuration_version,prompt_version,expected_span_count,status) VALUES ($1,$2,$3,$4,$5,'test','test','test','test','test',2,'succeeded')`, norm, doc, trans, jobs[1], attempts[1])
	run(`INSERT INTO segmentation_runs(id,document_id,normalization_version_id,job_id,attempt_id,configuration_version,target_token_count,overlap_token_count,expected_segment_count,status) VALUES ($1,$2,$3,$4,$5,'test',375,100,1,'succeeded')`, segRun, doc, norm, jobs[2], attempts[2])
	const passage = "Recovered line\nSecond line"
	run(`INSERT INTO document_segments(id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,0,$3,$4,$5,12)`, segment, segRun, recovered, last, passage)
	run(`INSERT INTO classification_runs(id,document_id,segmentation_run_id,job_id,attempt_id,provider_type,model,model_version,emotion_taxonomy_version,theme_taxonomy_version,configuration_version,base_threshold,theme_threshold,expected_segment_count,status) VALUES ($1,$2,$3,$4,$5,'test','test','test','emotions-v2','themes-v2','test',0.5,0.5,1,'succeeded')`, classified, doc, segRun, jobs[3], attempts[3])
	run(`INSERT INTO segment_classifications(id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,encode(sha256(convert_to($4,'UTF8')),'hex'),'["joy"]','{}','','[]','["family_life"]','{}')`, uuid.New(), classified, segment, passage)
	return segment
}

func TestPersonExactLabelRealSchemaHTTP(t *testing.T) {
	ctx, db := personRealSchemaDB(t)
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal("isolated mixed fixture", err)
		}
	}
	owner, person := uuid.New(), uuid.New()
	run(`INSERT INTO users(id,email,first_name,last_name) VALUES ($1,'mixed@example.test','Test','Owner')`, owner)
	token := "isolated-mixed-session"
	hash := sha256.Sum256([]byte(token))
	run(`INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), owner, hash[:])
	run(`INSERT INTO persons(id,first_name,portrait_filename,portrait_mime_type) VALUES ($1,'Ada','test.png','image/png')`, person)
	run(`INSERT INTO person_permissions(person_id,user_id,permission) VALUES ($1,$2,'read')`, person, owner)
	alias := uuid.New()
	run(`INSERT INTO person_aliases(id,user_id,person_id,alias) VALUES ($1,$2,$3,'private Ada')`, alias, owner, person)
	authorDoc, mentionDoc := uuid.New(), uuid.New()
	segment := addExactPersonDocument(t, ctx, db, authorDoc, owner, person, "author")
	addExactPersonDocument(t, ctx, db, mentionDoc, owner, person, "mention")
	handler := NewDiscoveryHandler(discovery.Service{})
	handler.EnablePersonSearch(discovery.PostgresPersonFirstPage{DB: db})
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", handler)
	request := func(role, kind, label, name string, signed bool, extra ...string) (int, discovery.PersonFirstPage) {
		t.Helper()
		decisions := []discovery.ReviewDecision{}
		for _, criterion := range []string{"author", "mentioned_people", "document_type", "date_or_time", "medium", "emotion", "theme", "semantic_context"} {
			status := "not_requested"
			if criterion == role || role == "mention" && criterion == "mentioned_people" || criterion == kind {
				status = "selected"
			}
			decisions = append(decisions, discovery.ReviewDecision{Criterion: criterion, Status: status})
		}
		input := discovery.AssemblyRequest{Query: "Ada and joy", ReferenceDate: "2026-11-06", Decisions: decisions, Mentioned: []discovery.ReviewedPerson{}, DocumentTypes: []string{}, Emotions: []discovery.ReviewedLabel{}, Themes: []discovery.ReviewedLabel{}, ConfirmUserReview: true}
		if len(extra) > 0 && extra[0] == "document_type" {
			input.DocumentTypes = []string{"letter"}
			for i := range input.Decisions {
				if input.Decisions[i].Criterion == "document_type" {
					input.Decisions[i].Status = "selected"
				}
			}
		}
		p := discovery.ReviewedPerson{Name: name, PersonID: person.String()}
		if role == "author" {
			input.Author = &p
		} else {
			input.Mentioned = []discovery.ReviewedPerson{p}
		}
		l := discovery.ReviewedLabel{RequestedTerm: label, Label: label, Match: "exact"}
		if kind == "emotion" {
			input.Emotions = []discovery.ReviewedLabel{l}
		} else {
			input.Themes = []discovery.ReviewedLabel{l}
		}
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/person-search", bytes.NewReader(raw))
		if signed {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var page discovery.PersonFirstPage
		if rec.Code == 200 {
			if err = json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, page
	}
	if status, _ := request("author", "emotion", "joy", "Ada", false); status != 401 {
		t.Fatal("unauthenticated mixed result", status)
	}
	if status, _ := request("author", "emotion", "joy", "Ada", true, "document_type"); status != 422 {
		t.Fatal("unsupported mixed document type was ignored", status)
	}
	for _, item := range []struct {
		role, kind, label, name string
		doc                     uuid.UUID
	}{{"author", "emotion", "joy", "Ada", authorDoc}, {"mention", "theme", "family_life", "private Ada", mentionDoc}} {
		code, page := request(item.role, item.kind, item.label, item.name, true)
		if code != 200 || len(page.Leads) != 1 || page.Scope != "reviewed_person_exact_label_first_page" || page.Leads[0].DocumentID != item.doc || page.Leads[0].SourceURL != "/documents/"+item.doc.String()+"#page=2" || page.Leads[0].ExactLabel == nil || page.Leads[0].ExactLabel.Label != item.label || page.Leads[0].Snippet != "Recovered line\nSecond line" || len(page.Leads[0].Pages) != 1 || page.Leads[0].Pages[0] != 2 {
			t.Fatalf("checked mixed card: status=%d %+v", code, page)
		}
	}
	// Move the emotion to another passage. The page and excerpt must move with
	// the winning labeled segment, never borrow its label for the old passage.
	var segRun, first, classRun uuid.UUID
	if err := db.QueryRow(ctx, `SELECT segmentation_run_id FROM document_segments WHERE id=$1`, segment).Scan(&segRun); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id FROM classification_runs WHERE document_id=$1`, authorDoc).Scan(&classRun); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id FROM document_spans WHERE transcription_version_id=(SELECT transcription_version_id FROM normalization_versions WHERE id=(SELECT normalization_version_id FROM segmentation_runs WHERE id=$1)) AND ordinal=0`, segRun).Scan(&first); err != nil {
		t.Fatal(err)
	}
	otherSegment := uuid.New()
	run(`UPDATE segmentation_runs SET expected_segment_count=2 WHERE id=$1`, segRun)
	run(`UPDATE classification_runs SET expected_segment_count=2 WHERE id=$1`, classRun)
	run(`UPDATE segment_classifications SET base_emotions='[]' WHERE segment_id=$1`, segment)
	run(`INSERT INTO document_segments(id,segmentation_run_id,ordinal,first_span_id,last_span_id,content,estimated_token_count) VALUES ($1,$2,1,$3,$3,'Outside',2)`, otherSegment, segRun, first)
	run(`INSERT INTO segment_classifications(id,classification_run_id,segment_id,content_sha256,base_emotions,base_scores,secondary_emotion,secondary_bases,themes,theme_scores) VALUES ($1,$2,$3,encode(sha256(convert_to('Outside','UTF8')),'hex'),'["joy"]','{}','','[]','[]','{}')`, uuid.New(), classRun, otherSegment)
	code, page := request("author", "emotion", "joy", "Ada", true)
	if code != 200 || len(page.Leads) != 1 || page.Leads[0].Snippet != "Outside" || page.Leads[0].SourceURL != "/documents/"+authorDoc.String()+"#page=9" {
		t.Fatal("label borrowed from another passage", code, page)
	}
	// A changed content hash anywhere in the complete run refuses the whole
	// request even if its selected passage itself was unchanged.
	run(`UPDATE document_segments SET content='stale' WHERE id=$1`, segment)
	if code, _ := request("author", "emotion", "joy", "Ada", true); code == 200 {
		t.Fatal("stale mixed evidence returned a page")
	}
	run(`UPDATE document_segments SET content='Recovered line\nSecond line' WHERE id=$1`, segment)
	run(`UPDATE classification_runs SET expected_segment_count=3 WHERE id=$1`, classRun)
	if code, page := request("author", "emotion", "joy", "Ada", true); code == 200 || len(page.Leads) != 0 {
		t.Fatal("incomplete run produced mixed cards", code, page)
	}
	run(`UPDATE classification_runs SET expected_segment_count=2 WHERE id=$1`, classRun)
	var pageInside uuid.UUID
	if err := db.QueryRow(ctx, `SELECT id FROM pages WHERE document_id=$1 AND page_number=2`, authorDoc).Scan(&pageInside); err != nil {
		t.Fatal(err)
	}
	run(`DELETE FROM page_spans WHERE page_id=$1`, pageInside)
	if code, page := request("author", "theme", "family_life", "Ada", true); code == 200 || len(page.Leads) != 0 {
		t.Fatal("missing selected-passage citation produced mixed card", code, page)
	}
	// Restore only the isolated fixture links for the subsequent cap assertion.
	var recovered, second uuid.UUID
	if err := db.QueryRow(ctx, `SELECT id FROM document_spans WHERE transcription_version_id=(SELECT transcription_version_id FROM normalization_versions WHERE id=(SELECT normalization_version_id FROM segmentation_runs WHERE id=$1)) AND ordinal=2`, segRun).Scan(&recovered); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id FROM document_spans WHERE transcription_version_id=(SELECT transcription_version_id FROM normalization_versions WHERE id=(SELECT normalization_version_id FROM segmentation_runs WHERE id=$1)) AND ordinal=1`, segRun).Scan(&second); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO page_spans(page_id,span_id,ordinal_on_page) VALUES ($1,$2,0),($1,$3,1)`, pageInside, recovered, second)
	// Permission-scoped Person candidates must be bounded BEFORE classification;
	// the 129th permitted association refuses rather than returning a partial page.
	run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) SELECT md5('mixed-cap-'||n)::uuid,'overbound','letter','visual','source.pdf','application/pdf','uploaded' FROM generate_series(1,129) n`)
	run(`INSERT INTO document_permissions(document_id,user_id,permission) SELECT md5('mixed-cap-'||n)::uuid,$1,'read' FROM generate_series(1,129) n`, owner)
	run(`INSERT INTO persons_documents(person_id,document_id,role) SELECT $1,md5('mixed-cap-'||n)::uuid,'author' FROM generate_series(1,129) n`, person)
	if code, page := request("author", "emotion", "joy", "Ada", true); code != 409 || len(page.Leads) != 0 {
		t.Fatal("overbound mixed request returned partial cards", code, page)
	}
	run(`DELETE FROM documents WHERE title='overbound'`)
	run(`DELETE FROM person_aliases WHERE id=$1`, alias)
	if code, _ := request("mention", "theme", "family_life", "private Ada", true); code != 409 {
		t.Fatal("revoked alias accepted", code)
	}
	run(`DELETE FROM document_permissions WHERE document_id=$1`, authorDoc)
	if code, page := request("author", "emotion", "joy", "Ada", true); code != 200 || len(page.Leads) != 0 {
		t.Fatal("revoked doc returned", code, page)
	}
	run(`DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, person, owner)
	if code, page := request("mention", "theme", "family_life", "Ada", true); code != 409 || len(page.Leads) != 0 {
		t.Fatal("revoked Person yielded mixed cards", code, page)
	}
}
