package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
)

func loadQueryTestPolicy(t *testing.T) discoveryquery.Policy {
	t.Helper()
	f, err := os.Open("../../../../config/discovery-query-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := discoveryquery.LoadPolicy(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestDiscoveryQueryV1FullSchemaScoresAllEligibleBeforeTop20(t *testing.T) {
	ctx, db := personRealSchemaDB(t)
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal("isolated query-v1 fixture", err)
		}
	}
	user := uuid.New()
	token := "isolated-query-v1-session"
	hash := sha256.Sum256([]byte(token))
	run(`INSERT INTO users(id,email,first_name,last_name) VALUES ($1,'query-v1@example.test','Test','Owner')`, user)
	run(`INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), user, hash[:])
	id := func(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }
	weak := make([]uuid.UUID, 20)
	for i := range weak {
		weak[i] = id(i + 1)
		run(`INSERT INTO documents(id,title,document_type,medium,document_date,document_date_precision,original_filename,declared_mime_type,upload_state) VALUES ($1,$2,'letter','visual','2010-01-01','day','x','text/plain','uploaded')`, weak[i], fmt.Sprintf("weak-%02d", i))
		run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, weak[i], user)
	}
	near := id(0)
	run(`INSERT INTO documents(id,title,document_type,medium,document_date,document_date_precision,original_filename,declared_mime_type,upload_state) VALUES ($1,'near, zero points','letter','visual','2016-01-01','year','x','text/plain','uploaded')`, near)
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, near, user)
	best := id(900)
	run(`INSERT INTO documents(id,title,document_type,medium,document_date,document_date_precision,original_filename,declared_mime_type,upload_state) VALUES ($1,'best after first 20','letter','visual','2020-01-01','year','x','text/plain','uploaded')`, best)
	run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, best, user)
	// This high-scoring but inaccessible row must not enter candidate scoring.
	private := id(901)
	run(`INSERT INTO documents(id,title,document_type,medium,document_date,document_date_precision,original_filename,declared_mime_type,upload_state) VALUES ($1,'private','letter','visual','2020-01-01','day','x','text/plain','uploaded')`, private)
	handler, err := NewDiscoveryQueryV1Handler(db, loadQueryTestPolicy(t))
	if err != nil {
		t.Fatal("v1 option vocabulary unavailable", err)
	}
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
	call := func(body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		var out map[string]any
		if err := json.Unmarshal(resp.Body.Bytes(), &out); err != nil {
			t.Fatal("invalid response", resp.Code)
		}
		return resp.Code, out
	}
	body := `{"version":"discovery-query-v1","criteria":{"date":{"min":"2020","max":"2020"},"document_type":"letter"}}`
	anonymous := httptest.NewRecorder()
	router.ServeHTTP(anonymous, httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(body)))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatal("anonymous query accepted", anonymous.Code)
	}
	status, out := call(body)
	if status != 200 {
		t.Fatalf("query failed: %d %+v", status, out)
	}
	cards := out["cards"].([]any)
	if len(cards) != 20 {
		t.Fatalf("got %d cards", len(cards))
	}
	first := cards[0].(map[string]any)
	if first["document_id"] != best.String() || first["score"].(float64) != 10 {
		t.Fatalf("SQL limited before scoring complete eligible set: first=%+v", first)
	}
	comps := first["components"].(map[string]any)
	dateComp := comps["date"].(map[string]any)
	if dateComp["status"] != "in_range" || dateComp["points"].(float64) != 5 {
		t.Fatalf("year-precision date scoring wrong: %+v", dateComp)
	}
	nearSeen := false
	for _, item := range cards {
		card := item.(map[string]any)
		if card["document_id"] == private.String() {
			t.Fatal("inaccessible row returned")
		}
		if card["document_id"] == near.String() {
			nearSeen = true
			dateStatus := card["components"].(map[string]any)["date"].(map[string]any)
			if dateStatus["status"] != "near" || dateStatus["points"].(float64) != 0 {
				t.Fatal("near date earned points or was not surfaced", dateStatus)
			}
		}
	}
	if !nearSeen {
		t.Fatal("near document missing from type-eligible page")
	}
	// Unsupported audio type is disclosed and excluded while a separate date criterion is served.
	status, out = call(`{"version":"discovery-query-v1","criteria":{"date":{"min":"2020","max":"2020"},"document_type":"audio"}}`)
	if status != 200 || len(out["unserved_criteria"].([]any)) != 1 || out["cards"].([]any)[0].(map[string]any)["document_id"] != best.String() {
		t.Fatal("unsupported enum option broke or silently altered a served date query", status, out)
	}
	// A valid serviceable request with no matches is a successful empty page.
	status, out = call(`{"version":"discovery-query-v1","criteria":{"document_type":"journal"}}`)
	if status != 200 || len(out["cards"].([]any)) != 0 {
		t.Fatal("valid empty search was not an empty success", status, out)
	}
	// Unsupported-only is 422, distinct from the valid empty success.
	status, out = call(`{"version":"discovery-query-v1","criteria":{"authors":{"names":["Ryan"]},"context":"journey"}}`)
	if status != 422 || out["unserved_criteria"] == nil {
		t.Fatal("unserviceable search was not disclosed", status, out)
	}
	// Overflow is signaled before returning any top-20 subset.
	policy := loadQueryTestPolicy(t)
	policy.Limits.MaxEligibleDocuments = 5
	bounded, err := NewDiscoveryQueryV1Handler(db, policy)
	if err != nil {
		t.Fatal("v1 option vocabulary unavailable", err)
	}
	limitedRouter := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(bounded))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(`{"version":"discovery-query-v1","criteria":{"document_type":"letter"}}`))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	resp := httptest.NewRecorder()
	limitedRouter.ServeHTTP(resp, req)
	if resp.Code != 422 || !bytes.Contains(resp.Body.Bytes(), []byte(`"candidate_limited":true`)) || bytes.Contains(resp.Body.Bytes(), []byte(`"cards"`)) {
		t.Fatal("overflow returned a partial top-20", resp.Code, resp.Body.String())
	}
}
