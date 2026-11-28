package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/ryangladden/archivelens/apps/server/internal/auth"
	"github.com/ryangladden/archivelens/apps/server/internal/discoveryquery"
	"github.com/ryangladden/archivelens/apps/server/internal/documents"
)

type fixedDiscoveryQueryEmbedder struct {
	calls        int
	providerType string
	model        string
	dimensions   int
}

func (e *fixedDiscoveryQueryEmbedder) EmbedQuery(_ context.Context, _ string) (documents.QueryEmbedding, error) {
	e.calls++
	providerType, model, dimensions := e.providerType, e.model, e.dimensions
	if providerType == "" {
		providerType = "ollama"
	}
	if model == "" {
		model = "bge-m3"
	}
	if dimensions == 0 {
		dimensions = 768
	}
	vector := make([]float64, dimensions)
	vector[0] = 1
	return documents.QueryEmbedding{ProviderType: providerType, EmbeddingSpaceID: "archive-embed-v1", Model: model, ModelVersion: "sha256:test", ConfigurationVersion: "segment-content-v1", Dimensions: dimensions, Metric: "cosine", Embedding: vector}, nil
}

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
			t.Fatal("isolated query-v1 fixture setup failed")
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
	embedder := &fixedDiscoveryQueryEmbedder{}
	handler, err := NewDiscoveryQueryV1Handler(db, loadQueryTestPolicy(t), embedder)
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
		t.Fatalf("query failed safely (status=%d)", status)
	}
	cards := out["cards"].([]any)
	if len(cards) != 20 {
		t.Fatalf("got %d cards", len(cards))
	}
	first := cards[0].(map[string]any)
	if first["document_id"] != best.String() || first["score"].(float64) != 10 {
		t.Fatal("SQL limited before scoring the complete eligible set")
	}
	comps := first["components"].(map[string]any)
	dateComp := comps["date"].(map[string]any)
	if dateComp["status"] != "in_range" || dateComp["points"].(float64) != 5 {
		t.Fatal("year-precision date scoring wrong")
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
		t.Fatalf("unsupported enum option altered a served query (status=%d)", status)
	}
	// A valid serviceable request with no matches is a successful empty page.
	status, out = call(`{"version":"discovery-query-v1","criteria":{"document_type":"journal"}}`)
	if status != 200 || len(out["cards"].([]any)) != 0 {
		t.Fatalf("valid empty search was not an empty success (status=%d)", status)
	}
	// Context-only search is served by one worker stub and discloses incomplete coverage.
	status, out = call(`{"version":"discovery-query-v1","criteria":{"context":"journey"}}`)
	if status != 200 || out["context_coverage"] == nil || len(out["cards"].([]any)) != 0 || embedder.calls != 1 {
		t.Fatalf("context-only query did not return checked empty coverage (status=%d calls=%d)", status, embedder.calls)
	}
	status, out = call(`{"version":"discovery-query-v1","criteria":{"authors":{"names":["Ryan"]},"context":"journey"}}`)
	if status != 200 || len(out["unserved_criteria"].([]any)) != 0 || embedder.calls != 2 {
		t.Fatalf("mixed context and Person query was not served once (status=%d calls=%d)", status, embedder.calls)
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
		t.Fatalf("overflow returned a partial top-20 (status=%d)", resp.Code)
	}
}

func TestDiscoveryQueryV1PersonEvidenceFullSchema(t *testing.T) {
	previousGinMode := gin.Mode()
	gin.SetMode(gin.ReleaseMode)
	defer gin.SetMode(previousGinMode)
	ctx, db := personRealSchemaDB(t)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal("isolated Person evidence fixture setup failed")
		}
	}
	owner, other := uuid.New(), uuid.New()
	run(`INSERT INTO users(id,email,first_name,last_name) VALUES ($1,'query-v1-owner@example.test','Test','Owner'),($2,'query-v1-other@example.test','Test','Other')`, owner, other)
	ownerToken, otherToken := "isolated-query-v1-owner", "isolated-query-v1-other"
	for user, token := range map[uuid.UUID]string{owner: ownerToken, other: otherToken} {
		hash := sha256.Sum256([]byte(token))
		run(`INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES ($1,$2,$3,now()+interval '1 hour')`, uuid.New(), user, hash[:])
	}
	addPerson := func(name string, users ...uuid.UUID) uuid.UUID {
		id := uuid.New()
		run(`INSERT INTO persons(id,first_name,portrait_filename,portrait_mime_type) VALUES ($1,$2,'test.png','image/png')`, id, name)
		for _, user := range users {
			run(`INSERT INTO person_permissions(person_id,user_id,permission) VALUES ($1,$2,'read')`, id, user)
		}
		return id
	}
	addAlias := func(user, person uuid.UUID, alias string) {
		run(`INSERT INTO person_aliases(id,user_id,person_id,alias) VALUES ($1,$2,$3,$4)`, uuid.New(), user, person, alias)
	}
	addDocument := func(title string, users ...uuid.UUID) uuid.UUID {
		id := uuid.New()
		run(`INSERT INTO documents(id,title,document_type,medium,original_filename,declared_mime_type,upload_state) VALUES ($1,$2,'letter','visual','source.png','image/png','uploaded')`, id, title)
		for _, user := range users {
			run(`INSERT INTO document_permissions(document_id,user_id,permission) VALUES ($1,$2,'read')`, id, user)
		}
		return id
	}
	associate := func(person, document uuid.UUID, role string) {
		run(`INSERT INTO persons_documents(person_id,document_id,role) VALUES ($1,$2,$3)`, person, document, role)
	}

	alexOne := addPerson("Alex", owner)
	alexTwo := addPerson("Alex", owner)
	aliasAuthor := addPerson("AliasAuthor", owner)
	relationshipAuthor := addPerson("RelationshipAuthor", owner)
	writer := addPerson("Writer", owner)
	acrossOne, acrossTwo := addPerson("Across", owner), addPerson("Across", owner)
	unassociatedWriter := addPerson("UnassociatedWriter", owner)
	selfPerson := addPerson("Self", owner)
	selfEdgeTarget := addPerson("SelfEdgeTarget", owner)
	selfReverseTarget := addPerson("SelfReverseTarget", owner)
	mentionAlias := addPerson("MentionAlias", owner)
	mentionFriend := addPerson("MentionFriend", owner)
	mentionEdge := addPerson("MentionEdge", owner)
	mentionCrossDocument := addPerson("MentionCrossDocument", owner)
	mentionReverse := addPerson("MentionReverse", owner)
	otherPrivate := addPerson("OtherPrivate", owner, other)

	addAlias(owner, aliasAuthor, "Private Author")
	addAlias(owner, mentionAlias, "Private Mention")
	addAlias(other, otherPrivate, "Private To Other")
	run(`INSERT INTO user_person_relationships(user_id,person_id,relationship) VALUES ($1,$2,'sister'),($1,$3,'friend')`, owner, relationshipAuthor, mentionFriend)
	run(`INSERT INTO user_self_persons(user_id,person_id) VALUES ($1,$2)`, owner, selfPerson)
	addEdge := func(from, to uuid.UUID, relationship, inverse string) {
		run(`INSERT INTO person_person_relationships(id,relationship_group_id,from_person_id,to_person_id,relationship,inverse_relationship) VALUES ($1,$2,$3,$4,$5,$6)`, uuid.New(), uuid.New(), from, to, relationship, inverse)
	}
	addEdge(selfPerson, selfEdgeTarget, "brother", "sibling")
	addEdge(selfEdgeTarget, selfPerson, "brother", "brother")
	addEdge(selfReverseTarget, selfPerson, "brother", "brother")
	addEdge(writer, mentionEdge, "sister", "sibling")
	addEdge(unassociatedWriter, mentionEdge, "sister", "sibling")
	addEdge(writer, mentionCrossDocument, "sister", "sibling")
	addEdge(mentionReverse, writer, "sister", "sister")

	// Twenty-five weaker type matches precede the strongest Person-scored card.
	for i := 0; i < 25; i++ {
		addDocument("weak metadata candidate", owner)
	}
	topDoc := addDocument("Person-scored top candidate", owner)
	for _, person := range []uuid.UUID{alexOne, alexTwo, aliasAuthor, relationshipAuthor} {
		associate(person, topDoc, "author")
	}
	metadataStatusDoc := addDocument("metadata-qualified without Person evidence", owner)
	run(`UPDATE documents SET document_date='2020-01-01',document_date_precision='day' WHERE id=$1`, metadataStatusDoc)
	acrossDocOne, acrossDocTwo := addDocument("first across-document match", owner), addDocument("second across-document match", owner)
	associate(acrossOne, acrossDocOne, "author")
	associate(acrossTwo, acrossDocTwo, "author")

	mentionDoc := addDocument("independent mention evidence", owner)
	associate(writer, mentionDoc, "author")
	for _, person := range []uuid.UUID{mentionAlias, mentionFriend, mentionEdge} {
		associate(person, mentionDoc, "mention")
	}
	// The unrelated writer has an edge to this mention but is not associated with mentionDoc.
	reverseDoc := addDocument("reverse edge must not match", owner)
	associate(writer, reverseDoc, "author")
	associate(mentionReverse, reverseDoc, "mention")
	noAuthorDoc := addDocument("cross-document author must not match", owner)
	associate(mentionCrossDocument, noAuthorDoc, "mention")
	selfDoc := addDocument("directed self edge evidence", owner)
	associate(selfEdgeTarget, selfDoc, "author")
	reverseSelfDoc := addDocument("reversed self edge must not match", owner)
	associate(selfReverseTarget, reverseSelfDoc, "author")

	aliasOnly := addPerson("AliasOnly", owner)
	aliasDoc := addDocument("alias revocation fixture", owner)
	associate(aliasOnly, aliasDoc, "author")
	aliasID := uuid.New()
	run(`INSERT INTO person_aliases(id,user_id,person_id,alias) VALUES ($1,$2,$3,'Owner Alias')`, aliasID, owner, aliasOnly)

	permissionOnly := addPerson("PermissionOnly", owner)
	permissionDoc := addDocument("permission revocation fixture", owner)
	associate(permissionOnly, permissionDoc, "author")
	documentPermissionOnly := addPerson("DocumentPermissionOnly", owner)
	documentPermissionDoc := addDocument("document permission revocation fixture", owner)
	associate(documentPermissionOnly, documentPermissionDoc, "author")
	associationOnly := addPerson("AssociationOnly", owner)
	associationDoc := addDocument("association revocation fixture", owner)
	associate(associationOnly, associationDoc, "author")
	relationOnly := addPerson("RelationOnly", owner)
	relationDoc := addDocument("relationship revocation fixture", owner)
	associate(relationOnly, relationDoc, "author")
	run(`INSERT INTO user_person_relationships(user_id,person_id,relationship) VALUES ($1,$2,'friend')`, owner, relationOnly)

	foreignAliasDoc := addDocument("private alias isolation fixture", owner, other)
	associate(otherPrivate, foreignAliasDoc, "author")

	handler, err := NewDiscoveryQueryV1Handler(db, loadQueryTestPolicy(t))
	if err != nil {
		t.Fatal("query handler initialization failed")
	}
	router := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(handler))
	query := func(router *gin.Engine, token string, criteria string) (int, discoveryquery.Result, []byte) {
		t.Helper()
		body := `{"version":"discovery-query-v1","criteria":` + criteria + `}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/discovery/query", bytes.NewBufferString(body))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		result := discoveryquery.Result{}
		if resp.Code == http.StatusOK {
			if json.Unmarshal(resp.Body.Bytes(), &result) != nil {
				t.Fatal("query response decoding failed")
			}
		}
		return resp.Code, result, resp.Body.Bytes()
	}
	findCard := func(result discoveryquery.Result, document uuid.UUID) *discoveryquery.Card {
		for i := range result.Cards {
			if result.Cards[i].DocumentID == document {
				return &result.Cards[i]
			}
		}
		return nil
	}
	findEvidence := func(card *discoveryquery.Card, option string) *discoveryquery.PersonOptionEvidence {
		if card == nil {
			return nil
		}
		for i := range card.PeopleEvidence {
			if card.PeopleEvidence[i].Option == option {
				return &card.PeopleEvidence[i]
			}
		}
		return nil
	}
	withPersonLimit := func(maxRows int) *gin.Engine {
		t.Helper()
		policy := loadQueryTestPolicy(t)
		policy.Limits.MaxPersonEvidenceRows = maxRows
		bounded, handlerErr := NewDiscoveryQueryV1Handler(db, policy)
		if handlerErr != nil {
			t.Fatal("bounded query handler initialization failed")
		}
		return NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(bounded))
	}

	status, ranked, rankedBody := query(router, ownerToken, `{"authors":{"names":["Alex","Private Author"],"relationship_to_user":"sister"},"document_type":"letter"}`)
	if status != http.StatusOK || ranked.TaxonomyCohort != nil || bytes.Contains(rankedBody, []byte(`"taxonomy_cohort"`)) ||
		len(ranked.Cards) != 20 || ranked.Cards[0].DocumentID != topDoc || ranked.Cards[0].Score != 25 {
		t.Fatal("Person evidence was not scored across the full eligible set before top-20")
	}
	top := findCard(ranked, topDoc)
	if top == nil || top.Components["author"].Points != 20 || top.Components["author"].Possible != 20 || top.Components["author"].Status != "matched" {
		t.Fatal("author sub-options did not earn their split group maximum")
	}
	nameEvidence := findEvidence(top, "authors.names")
	relationEvidence := findEvidence(top, "authors.relationship_to_user")
	if nameEvidence == nil || nameEvidence.Points != 10 || len(nameEvidence.People) != 3 || relationEvidence == nil || relationEvidence.Points != 10 || len(relationEvidence.People) != 1 || relationEvidence.People[0].PersonID != relationshipAuthor {
		t.Fatal("name alternatives or independent user-relationship evidence were not attributed")
	}
	namePeople := map[uuid.UUID]bool{}
	for _, item := range nameEvidence.People {
		namePeople[item.PersonID] = true
	}
	if !namePeople[alexOne] || !namePeople[alexTwo] || !namePeople[aliasAuthor] || namePeople[relationshipAuthor] {
		t.Fatal("ambiguous names were not ORed independently from relationship evidence")
	}

	// Private aliases are user-scoped even when both users can read the Person and document.
	status, ownerAlias, _ := query(router, ownerToken, `{"authors":{"names":["Private To Other"]}}`)
	if status != http.StatusOK || findCard(ownerAlias, foreignAliasDoc) != nil {
		t.Fatal("another user's private alias was visible")
	}
	status, otherAlias, _ := query(router, otherToken, `{"authors":{"names":["Private To Other"]}}`)
	if status != http.StatusOK || findCard(otherAlias, foreignAliasDoc) == nil {
		t.Fatal("the alias owner could not use their private alias")
	}

	status, mentions, _ := query(router, ownerToken, `{"mentions":{"names":["Private Mention"],"relationship_to_author":"sister","relationships_to_user":["friend"]}}`)
	mentionCard := findCard(mentions, mentionDoc)
	if status != http.StatusOK || mentionCard == nil || mentionCard.Components["mention"].Points != 15 || mentionCard.Components["mention"].Possible != 15 || mentionCard.Components["mention"].Status != "matched" {
		t.Fatalf("independent mention sub-options did not score (status=%d, cards=%d)", status, len(mentions.Cards))
	}
	mentionNameEvidence := findEvidence(mentionCard, "mentions.names")
	mentionUserEvidence := findEvidence(mentionCard, "mentions.relationships_to_user:friend")
	mentionAuthorEvidence := findEvidence(mentionCard, "mentions.relationship_to_author")
	if mentionNameEvidence == nil || mentionNameEvidence.Points != 5 || len(mentionNameEvidence.People) != 1 || mentionNameEvidence.People[0].PersonID != mentionAlias ||
		mentionUserEvidence == nil || mentionUserEvidence.Points != 5 || len(mentionUserEvidence.People) != 1 || mentionUserEvidence.People[0].PersonID != mentionFriend ||
		mentionAuthorEvidence == nil || mentionAuthorEvidence.Points != 5 || len(mentionAuthorEvidence.People) != 1 || mentionAuthorEvidence.People[0].PersonID != mentionEdge ||
		mentionAuthorEvidence.People[0].RelatedPersonID == nil || *mentionAuthorEvidence.People[0].RelatedPersonID != writer ||
		mentionAuthorEvidence.People[0].FromPersonID == nil || *mentionAuthorEvidence.People[0].FromPersonID != writer ||
		mentionAuthorEvidence.People[0].ToPersonID == nil || *mentionAuthorEvidence.People[0].ToPersonID != mentionEdge {
		t.Fatal("mention reasons were not attached to their exact permitted Persons and directed edge")
	}
	status, toAuthorOnly, _ := query(router, ownerToken, `{"mentions":{"relationship_to_author":"sister"}}`)
	if status != http.StatusOK || len(toAuthorOnly.Cards) != 1 || findCard(toAuthorOnly, mentionDoc) == nil || findCard(toAuthorOnly, noAuthorDoc) != nil || findCard(toAuthorOnly, reverseDoc) != nil {
		t.Fatal("mention-to-author matching borrowed a cross-document or reverse edge")
	}

	status, selfEdge, _ := query(router, ownerToken, `{"authors":{"relationship_to_user":"brother"}}`)
	selfCard := findCard(selfEdge, selfDoc)
	if status != http.StatusOK || selfCard == nil || findCard(selfEdge, reverseSelfDoc) != nil {
		t.Fatal("self-Person relationship used the wrong edge direction")
	}
	selfReason := findEvidence(selfCard, "authors.relationship_to_user")
	if selfReason == nil || len(selfReason.People) != 1 || selfReason.People[0].PersonID != selfEdgeTarget || selfReason.People[0].FromPersonID == nil || *selfReason.People[0].FromPersonID != selfPerson {
		t.Fatal("self-edge explanation did not retain its directed endpoints")
	}

	// A metadata-qualified card with a complete negative Person check is not mislabeled as a match.
	status, metadataOnly, metadataOnlyBody := query(router, ownerToken, `{"authors":{"names":["NoSuchPerson"]},"date":{"min":"2020","max":"2020"}}`)
	metadataCard := findCard(metadataOnly, metadataStatusDoc)
	if status != http.StatusOK || metadataOnly.TaxonomyCohort != nil || bytes.Contains(metadataOnlyBody, []byte(`"taxonomy_cohort"`)) ||
		len(metadataOnly.Cards) != 1 || metadataCard == nil || metadataCard.Components["author"].Status != "no_verified_match" || metadataCard.Components["author"].Points != 0 || len(metadataCard.PeopleEvidence) != 0 {
		t.Fatal("metadata-only card did not report a complete negative Person check")
	}

	// Two matches on one document and two matches spread over documents both overflow at max+1.
	status, belowBound, _ := query(withPersonLimit(3), ownerToken, `{"authors":{"names":["Alex"]}}`)
	belowCard := findCard(belowBound, topDoc)
	belowEvidence := findEvidence(belowCard, "authors.names")
	if status != http.StatusOK || len(belowBound.Cards) != 1 || belowEvidence == nil || len(belowEvidence.People) != 2 {
		t.Fatal("complete Person evidence below the configured row bound was not served")
	}
	for _, test := range []struct {
		name  string
		query string
	}{
		{name: "many-on-one-document", query: `{"authors":{"names":["Alex"]}}`},
		{name: "many-across-documents", query: `{"authors":{"names":["Across"]}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			status, _, body := query(withPersonLimit(1), ownerToken, test.query)
			if status != http.StatusUnprocessableEntity || !bytes.Contains(body, []byte(`"person_evidence_limited":true`)) || !bytes.Contains(body, []byte(`"person_evidence_status":"unknown"`)) || bytes.Contains(body, []byte(`"cards"`)) {
				t.Fatal("Person evidence overflow did not fail safely without cards")
			}
		})
	}

	// Every mutation is followed by a new request; no cached identity or edge result may survive.
	status, _, _ = query(router, ownerToken, `{"authors":{"names":["Owner Alias"]}}`)
	if status != http.StatusOK {
		t.Fatal("alias search failed before revocation")
	}
	run(`DELETE FROM person_aliases WHERE id=$1`, aliasID)
	status, result, _ := query(router, ownerToken, `{"authors":{"names":["Owner Alias"]}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked alias")
	}
	status, result, _ = query(router, ownerToken, `{"authors":{"names":["PermissionOnly"]}}`)
	if status != http.StatusOK || findCard(result, permissionDoc) == nil {
		t.Fatal("permission fixture did not match before revocation")
	}
	run(`DELETE FROM person_permissions WHERE person_id=$1 AND user_id=$2`, permissionOnly, owner)
	status, result, _ = query(router, ownerToken, `{"authors":{"names":["PermissionOnly"]}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked Person permission")
	}
	status, result, _ = query(router, ownerToken, `{"authors":{"names":["DocumentPermissionOnly"]}}`)
	if status != http.StatusOK || findCard(result, documentPermissionDoc) == nil {
		t.Fatal("document-permission fixture did not match before revocation")
	}
	run(`DELETE FROM document_permissions WHERE document_id=$1 AND user_id=$2`, documentPermissionDoc, owner)
	status, result, _ = query(router, ownerToken, `{"authors":{"names":["DocumentPermissionOnly"]}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked document permission")
	}
	status, result, _ = query(router, ownerToken, `{"authors":{"names":["AssociationOnly"]}}`)
	if status != http.StatusOK || findCard(result, associationDoc) == nil {
		t.Fatal("association fixture did not match before revocation")
	}
	run(`DELETE FROM persons_documents WHERE person_id=$1 AND document_id=$2`, associationOnly, associationDoc)
	status, result, _ = query(router, ownerToken, `{"authors":{"names":["AssociationOnly"]}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked document association")
	}
	status, result, _ = query(router, ownerToken, `{"authors":{"relationship_to_user":"friend"}}`)
	if status != http.StatusOK || findCard(result, relationDoc) == nil {
		t.Fatal("relationship fixture did not match before revocation")
	}
	run(`DELETE FROM user_person_relationships WHERE user_id=$1 AND person_id=$2`, owner, relationOnly)
	status, result, _ = query(router, ownerToken, `{"authors":{"relationship_to_user":"friend"}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked user relationship")
	}
	run(`DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2`, writer, mentionEdge)
	status, result, _ = query(router, ownerToken, `{"mentions":{"relationship_to_author":"sister"}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked directed edge")
	}
	run(`DELETE FROM person_person_relationships WHERE from_person_id=$1 AND to_person_id=$2`, selfPerson, selfEdgeTarget)
	status, result, _ = query(router, ownerToken, `{"authors":{"relationship_to_user":"brother"}}`)
	if status != http.StatusOK || len(result.Cards) != 0 {
		t.Fatal("fresh request retained a revoked self edge")
	}

	for i := 0; i < 6; i++ {
		doc := addDocument("overflow Person candidate", owner)
		associate(alexOne, doc, "author")
	}
	limitedPolicy := loadQueryTestPolicy(t)
	limitedPolicy.Limits.MaxEligibleDocuments = 5
	limited, err := NewDiscoveryQueryV1Handler(db, limitedPolicy)
	if err != nil {
		t.Fatal("bounded query handler initialization failed")
	}
	limitedRouter := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(limited))
	status, _, overflowBody := query(limitedRouter, ownerToken, `{"authors":{"names":["Alex"]}}`)
	if status != http.StatusUnprocessableEntity || !bytes.Contains(overflowBody, []byte(`"candidate_limited":true`)) || bytes.Contains(overflowBody, []byte(`"cards"`)) {
		t.Fatal("Person-candidate overflow returned partial cards")
	}

	unavailable := *handler
	unavailable.store.DB = nil
	unavailableRouter := NewRouter(db, auth.NewService(auth.NewPostgresStore(db), time.Hour), nil, nil, nil, nil, nil, "internal", nil, WithDiscoveryQueryV1(&unavailable))
	var safeLogs bytes.Buffer
	previousLogger := log.Logger
	t.Cleanup(func() { log.Logger = previousLogger })
	log.Logger = zerolog.New(&safeLogs)
	status, _, failureBody := query(unavailableRouter, ownerToken, `{"authors":{"names":["Private Author"]}}`)
	log.Logger = previousLogger
	if status != http.StatusServiceUnavailable || bytes.Contains(failureBody, []byte("Private Author")) || bytes.Contains(failureBody, []byte("AliasAuthor")) || bytes.Contains(failureBody, []byte(`"cards"`)) || bytes.Contains(failureBody, []byte(`"components"`)) || bytes.Contains(safeLogs.Bytes(), []byte("Private Author")) || bytes.Contains(safeLogs.Bytes(), []byte("AliasAuthor")) {
		t.Fatal("dependency failure was not safely disclosed or logged")
	}
}
