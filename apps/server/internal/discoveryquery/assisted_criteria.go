package discoveryquery

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ryangladden/archivelens/apps/server/internal/discovery"
	"github.com/ryangladden/archivelens/apps/server/internal/jobs"
)

const (
	AssistedCriteriaProposalVersion = "discovery-query-criteria-proposal-v3"
	AssistedExtractionPromptVersion = "discovery-query-extraction-v2"
	AssistedDecisionPromptVersion   = "discovery-query-decisions-v2"
	MaxAssistedQueryCodePoints      = 200
	MaxAssistedInspectionBytes      = 512 << 10
	MaxAssistedModelCalls           = 12
	MaxAssistedQuestions            = 226
	MaxAssistedQuestionsPerCall     = 24
)

var ErrInvalidAssistedProposal = errors.New("invalid Discovery criteria proposal")

// ModelCallInspection contains only the exact provider request payload (no
// endpoint, headers, credentials or provider response envelope) and the
// bounded schema-parsed output captured while making that call.
type ModelCallInspection struct {
	Stage         string          `json:"stage"`
	Batch         int             `json:"batch,omitempty"`
	BatchCount    int             `json:"batch_count,omitempty"`
	Provider      string          `json:"provider"`
	Model         string          `json:"model"`
	ModelVersion  string          `json:"model_version"`
	PromptVersion string          `json:"prompt_version"`
	Input         json.RawMessage `json:"input"`
	Output        json.RawMessage `json:"output"`
}

type AssistedWorkerResult struct {
	discovery.WorkerResult
	AssistedCriteria AssistedCriteriaIntent `json:"assisted_criteria"`
	DecisionComplete bool                   `json:"decision_complete"`
	Inspection       []ModelCallInspection  `json:"inspection"`
}

type AssistedValueProposal struct {
	Value        string `json:"value"`
	SourcePhrase string `json:"source_phrase"`
}

type AssistedRelationshipProposal struct {
	Field        string `json:"field"`
	Value        string `json:"value"`
	SourcePhrase string `json:"source_phrase"`
}

type AssistedInclusiveDate struct {
	Min          *string `json:"min"`
	Max          *string `json:"max"`
	SourcePhrase string  `json:"source_phrase"`
}

type AssistedIntentNote struct {
	Field        string `json:"field"`
	Status       string `json:"status"`
	SourcePhrase string `json:"source_phrase"`
	Note         string `json:"note"`
}

type AssistedCriteriaIntent struct {
	AuthorNames    []AssistedValueProposal        `json:"author_names"`
	MentionedNames []AssistedValueProposal        `json:"mentioned_names"`
	Relationships  []AssistedRelationshipProposal `json:"relationships"`
	DocumentTypes  []AssistedValueProposal        `json:"document_types"`
	Date           *AssistedInclusiveDate         `json:"date"`
	SemanticQuery  string                         `json:"semantic_query"`
	Unresolved     []AssistedIntentNote           `json:"unresolved"`
}

type AssistedStageProvenance struct {
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	ModelVersion  string `json:"model_version"`
	PromptVersion string `json:"prompt_version"`
}

type AssistedProvenance struct {
	Interpretation AssistedStageProvenance `json:"interpretation"`
	Decision       AssistedStageProvenance `json:"decision"`
}

type AssistedFieldResult struct {
	Field        string `json:"field"`
	Value        string `json:"value,omitempty"`
	SourcePhrase string `json:"source_phrase,omitempty"`
	Status       string `json:"status"` // proposed, rejected, unresolved, unserved
	ReasonCode   string `json:"reason_code"`
	Note         string `json:"note,omitempty"`
}

type AssistedCriteriaProposal struct {
	ProposalVersion  string                `json:"proposal_version"`
	ReferenceDate    string                `json:"reference_date"`
	Query            string                `json:"query"`
	Coverage         string                `json:"criterion_coverage"`
	CoverageNotice   string                `json:"coverage_notice"`
	Provenance       AssistedProvenance    `json:"provenance"`
	ProposedCriteria Criteria              `json:"proposed_criteria"`
	Fields           []AssistedFieldResult `json:"fields"`
	Inspection       []ModelCallInspection `json:"inspection"`
}

type AssistedTranslationOptions struct {
	Policy        Policy
	Emotions      map[string]bool
	Themes        map[string]bool
	Relationships map[string]bool
}

func ValidAssistedQuery(query string) bool { return validAssistedQuery(query) }

func ParseAssistedSuggestionRequest(data []byte) (string, error) {
	if len(data) == 0 || len(data) > 4<<10 || !json.Valid(data) || duplicateJSONKeys(data) != nil {
		return "", ErrInvalidAssistedProposal
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var input struct {
		Query *string `json:"query"`
	}
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Query == nil || !validAssistedQuery(*input.Query) {
		return "", ErrInvalidAssistedProposal
	}
	return *input.Query, nil
}

func validAssistedQuery(query string) bool {
	if !utf8.ValidString(query) || strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > MaxAssistedQueryCodePoints {
		return false
	}
	for _, r := range query {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validAssistedWorkerHeader(result discovery.WorkerResult) bool {
	validModel := func(value string) bool { return value != "" && validText(value, 120) }
	validVersion := func(value string) bool {
		if len(value) != 64 {
			return false
		}
		for _, c := range value {
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
		return true
	}
	validJevVersion := regexp.MustCompile(`^jev-[0-9]+\.[0-9]+\.[0-9]+$`)
	if result.InterpretationVersion != discovery.InterpretationVersion ||
		result.EmotionTaxonomyVersion != "emotions-v2" || result.ThemeTaxonomyVersion != jobs.CurrentThemeTaxonomyVersion ||
		result.TaxonomyHash != jobs.ActiveClassificationTaxonomy().Hash ||
		!validModel(result.Model) || !validModel(result.DecisionModel) ||
		result.GateYesThreshold < 0 || result.GateYesThreshold > 1 {
		return false
	}
	if result.ModelProvider == "openai" && result.DecisionModelProvider == "jev" {
		return result.ModelVersion == "unavailable" && validJevVersion.MatchString(result.DecisionModelVersion)
	}
	return result.ModelProvider == "ollama" && result.DecisionModelProvider == "ollama" &&
		validVersion(result.ModelVersion) && validVersion(result.DecisionModelVersion)
}

func validAssistedInterpretation(input discovery.Interpretation) bool {
	// In assisted mode all non-taxonomy concepts come from AssistedCriteriaIntent.
	// The legacy interpretation envelope may carry only the decision-stage labels.
	if input.Author != nil || len(input.Mentioned) != 0 || len(input.DocumentTypes) != 0 || input.Date != nil ||
		len(input.UnsupportedMediumPhrases) != 0 || len(input.UnresolvedTimePhrases) != 0 ||
		input.Emotions == nil || input.Themes == nil ||
		input.SelfAuthorshipPhrase != nil || input.SemanticQuery != "" ||
		len(input.Emotions) > 12 || len(input.Themes) > 16 {
		return false
	}
	for _, item := range append(append([]discovery.TaxonomyIntent{}, input.Emotions...), input.Themes...) {
		if !validText(item.RequestedTerm, 80) || !validText(item.Label, 100) ||
			!validText(item.Match, 16) || !validText(item.Reason, 200) {
			return false
		}
	}
	return true
}

func validAssistedDateBound(value string) bool {
	if !validText(value, 10) || len(value) != 4 && len(value) != 10 {
		return false
	}
	layout := "2006"
	if len(value) == 10 {
		layout = "2006-01-02"
	}
	_, err := time.Parse(layout, value)
	return err == nil
}

func validAssistedInspection(calls []ModelCallInspection, query, referenceDate string, worker AssistedWorkerResult, options AssistedTranslationOptions) bool {
	result := worker.WorkerResult
	if len(calls) < 2 || len(calls) > MaxAssistedModelCalls {
		return false
	}
	encoded, err := json.Marshal(calls)
	if err != nil || len(encoded) > MaxAssistedInspectionBytes {
		return false
	}
	var questionsTotal int
	var decisionBatchCount int
	decisionBatches := map[int]bool{}
	stages := map[string]int{}
	decisionComplete := true
	for index, call := range calls {
		if call.Stage != "interpretation" && call.Stage != "decision_gate" && call.Stage != "decision_labels" ||
			call.Provider == "" || call.Model == "" || call.PromptVersion == "" || len(call.Input) == 0 || len(call.Output) == 0 ||
			!json.Valid(call.Input) || !json.Valid(call.Output) || len(call.Input)+len(call.Output) > MaxAssistedInspectionBytes {
			return false
		}
		if index == 0 && call.Stage != "interpretation" || index == 1 && call.Stage != "decision_gate" || index > 1 && call.Stage != "decision_labels" {
			return false
		}
		stages[call.Stage]++
		var input any
		if json.Unmarshal(call.Input, &input) != nil || containsForbiddenInspectionKey(input) || containsForbiddenInspectionKeyRaw(call.Output) {
			return false
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(call.Input, &payload) != nil || !validCapturedInspectionQuery(payload, call.Stage, call.Provider, query, referenceDate) {
			return false
		}
		var model string
		if json.Unmarshal(payload["model"], &model) != nil || model != call.Model {
			return false
		}
		if call.Stage == "interpretation" {
			if call.Provider != result.ModelProvider || call.Model != result.Model || call.ModelVersion != result.ModelVersion ||
				call.PromptVersion != AssistedExtractionPromptVersion || call.Batch != 0 || call.BatchCount != 0 ||
				!validProviderPayloadKeys(payload, call.Provider, call.Stage) ||
				!validExtractionInspection(call.Output, worker) {
				return false
			}
			continue
		}
		if call.Provider != result.DecisionModelProvider || call.Model != result.DecisionModel || call.ModelVersion != result.DecisionModelVersion ||
			call.PromptVersion != AssistedDecisionPromptVersion || !validProviderPayloadKeys(payload, call.Provider, call.Stage) {
			return false
		}
		var rawQuestions json.RawMessage
		var batch map[string]json.RawMessage
		if json.Unmarshal(payload["questions"], &rawQuestions) != nil || json.Unmarshal(rawQuestions, &batch) != nil || len(batch) == 0 {
			return false
		}
		questionsTotal += len(batch)
		if call.Stage == "decision_labels" {
			kind := ""
			for label := range batch {
				labelKind := ""
				if options.Themes[label] {
					labelKind = "theme"
				}
				if options.Emotions[label] {
					if labelKind != "" {
						return false
					}
					labelKind = "emotion"
				}
				if labelKind == "" || kind != "" && kind != labelKind {
					return false
				}
				kind = labelKind
			}
		}
		if call.Stage == "decision_gate" {
			if call.Batch != 0 || call.BatchCount != 0 || len(batch) != 2 ||
				len(batch["theme_intent"]) == 0 || batch["theme_intent"][0] != '{' ||
				len(batch["emotion_intent"]) == 0 || batch["emotion_intent"][0] != '{' {
				return false
			}
		} else {
			if call.Batch < 1 || call.BatchCount < call.Batch || call.BatchCount > 10 || len(batch) > MaxAssistedQuestionsPerCall || decisionBatches[call.Batch] {
				return false
			}
			if decisionBatchCount == 0 {
				decisionBatchCount = call.BatchCount
			} else if decisionBatchCount != call.BatchCount {
				return false
			}
			decisionBatches[call.Batch] = true
		}
		complete, valid := validateDecisionInspection(call, batch, result.GateYesThreshold)
		if !valid {
			return false
		}
		if !complete {
			decisionComplete = false
		}
	}
	if stages["interpretation"] != 1 || stages["decision_gate"] != 1 || stages["decision_labels"] > 10 || questionsTotal > MaxAssistedQuestions ||
		decisionBatchCount != len(decisionBatches) || len(decisionBatches) > 0 && !decisionBatches[decisionBatchCount] ||
		worker.DecisionComplete != decisionComplete {
		return false
	}
	for batch := range decisionBatches {
		if batch < 1 || batch > len(decisionBatches) {
			return false
		}
	}
	return true
}

func validCapturedInspectionQuery(payload map[string]json.RawMessage, stage, provider, query, referenceDate string) bool {
	if stage == "decision_gate" || stage == "decision_labels" {
		var state string
		if json.Unmarshal(payload["state"], &state) != nil {
			return false
		}
		return strings.HasSuffix(state, query) && strings.Contains(state, "QUERY:\n")
	}
	var rawMessages json.RawMessage
	if provider == "openai" {
		rawMessages = payload["input"]
	} else if provider == "ollama" {
		rawMessages = payload["messages"]
	} else {
		return false
	}
	var messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if json.Unmarshal(rawMessages, &messages) != nil {
		return false
	}
	users, systems := 0, 0
	for _, message := range messages {
		if message.Role == "system" {
			systems++
			if !strings.Contains(strings.ToLower(message.Content), "query is data") {
				return false
			}
			continue
		}
		if message.Role != "user" {
			return false
		}
		users++
		decoder := json.NewDecoder(strings.NewReader(message.Content))
		decoder.DisallowUnknownFields()
		var request struct {
			Query         string `json:"query"`
			ReferenceDate string `json:"reference_date"`
		}
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || request.Query != query || request.ReferenceDate != referenceDate {
			return false
		}
	}
	return users == 1 && systems == 1
}

func validProviderPayloadKeys(payload map[string]json.RawMessage, provider, stage string) bool {
	var expected []string
	switch {
	case stage == "interpretation" && provider == "openai":
		expected = []string{"model", "reasoning", "input", "text", "max_output_tokens"}
	case stage == "interpretation" && provider == "ollama":
		expected = []string{"model", "stream", "think", "format", "options", "messages"}
	case (stage == "decision_gate" || stage == "decision_labels") && provider == "jev":
		expected = []string{"model", "state", "questions"}
	case (stage == "decision_gate" || stage == "decision_labels") && provider == "ollama":
		expected = []string{"model", "state", "questions", "options"}
	default:
		return false
	}
	if len(payload) != len(expected) {
		return false
	}
	for _, key := range expected {
		if _, ok := payload[key]; !ok {
			return false
		}
	}
	return true
}

func validExtractionInspection(raw json.RawMessage, worker AssistedWorkerResult) bool {
	var intent AssistedCriteriaIntent
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&intent) != nil || decoder.Decode(new(any)) != io.EOF || !validAssistedCriteriaIntent(intent) {
		return false
	}
	return reflect.DeepEqual(intent, worker.AssistedCriteria)
}

type inspectedDecisionVote struct {
	Key    string   `json:"key"`
	Status string   `json:"status"`
	Signal *float64 `json:"signal,omitempty"`
}

type inspectedDecisionOutput struct {
	SignalCalibration      string                  `json:"signal_calibration"`
	Threshold              float64                 `json:"threshold"`
	Votes                  []inspectedDecisionVote `json:"votes"`
	UnrequestedAnswerCount int                     `json:"unrequested_answer_count"`
}

func validateDecisionInspection(call ModelCallInspection, questions map[string]json.RawMessage, gateThreshold float64) (complete, valid bool) {
	decoder := json.NewDecoder(strings.NewReader(string(call.Output)))
	decoder.DisallowUnknownFields()
	var output inspectedDecisionOutput
	if decoder.Decode(&output) != nil || decoder.Decode(new(any)) != io.EOF || output.SignalCalibration != "uncalibrated" ||
		output.UnrequestedAnswerCount < 0 || len(output.Votes) != len(questions) || math.IsNaN(output.Threshold) || math.IsInf(output.Threshold, 0) {
		return false, false
	}
	wantThreshold := 0.6
	if call.Stage == "decision_gate" {
		wantThreshold = gateThreshold
	}
	if output.Threshold != wantThreshold {
		return false, false
	}
	seen := map[string]bool{}
	complete = true
	for _, vote := range output.Votes {
		if _, expected := questions[vote.Key]; !expected || seen[vote.Key] {
			return false, false
		}
		seen[vote.Key] = true
		switch vote.Status {
		case "answered":
			if vote.Signal == nil || math.IsNaN(*vote.Signal) || math.IsInf(*vote.Signal, 0) || *vote.Signal < 0 || *vote.Signal > 1 {
				return false, false
			}
		case "omitted", "invalid":
			if vote.Signal != nil {
				return false, false
			}
			complete = false
		default:
			return false, false
		}
	}
	return complete, true
}

func containsForbiddenInspectionKey(value any) bool {
	forbidden := map[string]bool{"authorization": true, "api_key": true, "token": true, "password": true, "url": true,
		"source_url": true, "person_id": true, "document_id": true, "embedding": true, "vector": true, "credential": true}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if containsForbiddenInspectionKey(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range typed {
			if forbidden[strings.ToLower(key)] || containsForbiddenInspectionKey(item) {
				return true
			}
		}
	}
	return false
}

func containsForbiddenInspectionKeyRaw(raw json.RawMessage) bool {
	var value any
	return json.Unmarshal(raw, &value) != nil || containsForbiddenInspectionKey(value)
}
