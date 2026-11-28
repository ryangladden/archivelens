package jobs

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	classificationTaxonomyVersion = 1
	maxTaxonomyConfigBytes        = 256 << 10
	maxTaxonomyCriteriaRunes      = 640
	maxEmotionLabels              = 64
	maxThemeLabels                = 160
)

var taxonomyKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type TaxonomyCriteria struct {
	Classification string `json:"classification" yaml:"classification"`
	Query          string `json:"query" yaml:"query"`
}
type EffectiveTag struct {
	Key             string           `json:"key"`
	Criteria        TaxonomyCriteria `json:"criteria"`
	Threshold       float64          `json:"threshold"`
	Parents         []string         `json:"parents,omitempty"`
	RequiresAllBase bool             `json:"requires_all_base,omitempty"`
}
type TaxonomyManifest struct {
	Version  int                          `json:"version"`
	Hash     string                       `json:"hash"`
	Emotions map[string]string            `json:"emotions"`
	Themes   map[string]string            `json:"themes"`
	Complete map[string]map[string]string `json:"complete,omitempty"`
}
type EffectiveClassificationTaxonomy struct {
	Hash              string
	EmotionThreshold  float64
	ThemeThreshold    float64
	EmotionGated      bool
	ThemeGated        bool
	BaseEmotions      map[string]EffectiveTag
	SecondaryEmotions map[string]EffectiveTag
	Themes            map[string]EffectiveTag
	Manifest          TaxonomyManifest
}

type taxonomyFile struct {
	Version        int `yaml:"version"`
	Classification struct {
		Thresholds struct {
			Emotion *float64 `yaml:"emotion"`
			Theme   *float64 `yaml:"theme"`
		} `yaml:"thresholds"`
		Emotions taxonomyCategory `yaml:"emotions"`
		Themes   taxonomyCategory `yaml:"themes"`
	} `yaml:"classification"`
}
type taxonomyCategory struct {
	IncludeDefaults *bool                  `yaml:"include_defaults"`
	Gated           *bool                  `yaml:"gated"`
	Tags            map[string]taxonomyTag `yaml:"tags"`
}
type taxonomyTag struct {
	Criteria         *TaxonomyCriteria      `yaml:"criteria"`
	Threshold        *float64               `yaml:"threshold"`
	InheritSecondary *bool                  `yaml:"inherit_secondary"`
	SecondaryTags    map[string]taxonomyTag `yaml:"secondary_tags"`
}

var activeTaxonomyMu sync.RWMutex
var activeTaxonomy = defaultClassificationTaxonomy()

func defaultClassificationTaxonomy() *EffectiveClassificationTaxonomy {
	value, err := buildEffectiveClassificationTaxonomy(nil)
	if err != nil {
		panic("invalid embedded classification taxonomies")
	}
	return value
}

// ActiveClassificationTaxonomy is an immutable process-wide snapshot. Main loads
// it before starting HTTP handlers or the worker dispatcher.
func ActiveClassificationTaxonomy() *EffectiveClassificationTaxonomy {
	activeTaxonomyMu.RLock()
	defer activeTaxonomyMu.RUnlock()
	return activeTaxonomy
}
func SetActiveClassificationTaxonomy(value *EffectiveClassificationTaxonomy) {
	if value == nil {
		panic("nil classification taxonomy")
	}
	activeTaxonomyMu.Lock()
	activeTaxonomy = value
	activeTaxonomyMu.Unlock()
}

func LoadClassificationTaxonomy(path string) (*EffectiveClassificationTaxonomy, error) {
	if path == "" {
		path = os.Getenv("CLASSIFICATION_TAXONOMY_CONFIG_PATH")
	}
	if path == "" {
		if _, err := os.Stat("/etc/archivelens/classification-taxonomy.yaml"); err == nil {
			path = "/etc/archivelens/classification-taxonomy.yaml"
		} else if cwd, cwdErr := os.Getwd(); cwdErr == nil {
			for directory := cwd; ; directory = filepath.Dir(directory) {
				candidate := filepath.Join(directory, "config/classification-taxonomy.example.yaml")
				if _, statErr := os.Stat(candidate); statErr == nil {
					path = candidate
					break
				}
				parent := filepath.Dir(directory)
				if parent == directory {
					break
				}
			}
		}
	}
	if path == "" {
		return buildEffectiveClassificationTaxonomy(nil)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("classification taxonomy configuration is unavailable")
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxTaxonomyConfigBytes {
		return nil, errors.New("classification taxonomy configuration exceeds its size limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("classification taxonomy configuration is unavailable")
	}
	return buildEffectiveClassificationTaxonomy(data)
}

func rejectDuplicateYAMLKeys(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || seen[key.Value] {
				return errors.New("classification taxonomy contains duplicate or invalid keys")
			}
			seen[key.Value] = true
		}
	}
	for _, child := range node.Content {
		if err := rejectDuplicateYAMLKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func buildEffectiveClassificationTaxonomy(data []byte) (*EffectiveClassificationTaxonomy, error) {
	var file taxonomyFile
	if len(data) > 0 {
		var node yaml.Node
		decoder := yaml.NewDecoder(strings.NewReader(string(data)))
		if err := decoder.Decode(&node); err != nil {
			return nil, errors.New("classification taxonomy configuration is invalid")
		}
		if err := rejectDuplicateYAMLKeys(&node); err != nil {
			return nil, err
		}
		var extra yaml.Node
		if err := decoder.Decode(&extra); err != io.EOF {
			return nil, errors.New("classification taxonomy configuration must contain one document")
		}
		strictDecoder := yaml.NewDecoder(bytes.NewReader(data))
		strictDecoder.KnownFields(true)
		if err := strictDecoder.Decode(&file); err != nil {
			return nil, errors.New("classification taxonomy configuration is invalid")
		}
		var root map[string]any
		if err := node.Decode(&root); err != nil || len(root) != 2 || root["version"] == nil || root["classification"] == nil {
			return nil, errors.New("classification taxonomy configuration has an invalid root")
		}
		if file.Version != classificationTaxonomyVersion {
			return nil, errors.New("unsupported classification taxonomy configuration version")
		}
	} else {
		file.Version = classificationTaxonomyVersion
	}

	defaults, err := defaultTagCatalogs()
	if err != nil {
		return nil, err
	}
	result := &EffectiveClassificationTaxonomy{EmotionThreshold: .5, ThemeThreshold: .5, EmotionGated: true, ThemeGated: false,
		BaseEmotions: map[string]EffectiveTag{}, SecondaryEmotions: map[string]EffectiveTag{}, Themes: map[string]EffectiveTag{}}
	if file.Classification.Thresholds.Emotion != nil {
		result.EmotionThreshold = *file.Classification.Thresholds.Emotion
	}
	if file.Classification.Thresholds.Theme != nil {
		result.ThemeThreshold = *file.Classification.Thresholds.Theme
	}
	if result.EmotionThreshold < 0 || result.EmotionThreshold > 1 || result.ThemeThreshold < 0 || result.ThemeThreshold > 1 {
		return nil, errors.New("classification thresholds must be within [0,1]")
	}
	for key, tag := range defaults.bases {
		tag.Threshold = result.EmotionThreshold
		defaults.bases[key] = tag
	}
	for key, tag := range defaults.secondary {
		tag.Threshold = result.EmotionThreshold
		defaults.secondary[key] = tag
	}
	for key, tag := range defaults.themes {
		tag.Threshold = result.ThemeThreshold
		defaults.themes[key] = tag
	}
	if file.Classification.Emotions.Gated != nil {
		result.EmotionGated = *file.Classification.Emotions.Gated
	}
	if file.Classification.Themes.Gated != nil {
		result.ThemeGated = *file.Classification.Themes.Gated
	}
	includeEmotions := file.Classification.Emotions.IncludeDefaults == nil || *file.Classification.Emotions.IncludeDefaults
	includeThemes := file.Classification.Themes.IncludeDefaults == nil || *file.Classification.Themes.IncludeDefaults
	if includeEmotions {
		for key, tag := range defaults.bases {
			result.BaseEmotions[key] = tag
		}
	}
	if includeThemes {
		for key, tag := range defaults.themes {
			result.Themes[key] = tag
		}
	}
	if includeEmotions {
		for key, tag := range defaults.secondary {
			result.SecondaryEmotions[key] = tag
		}
	} else {
		// Neutral is a reserved, unscored fallback returned by every classifier
		// when no eligible secondary candidate passes its threshold. Keep its
		// definition queryable even when the operator excludes defaults.
		result.SecondaryEmotions["neutral"] = defaults.secondary["neutral"]
	}
	for key, overlay := range file.Classification.Emotions.Tags {
		if err := validateTagKey(key); err != nil {
			return nil, err
		}
		base, exists := defaults.bases[key]
		if !exists {
			base = EffectiveTag{Key: key, Threshold: result.EmotionThreshold}
		}
		base, err = applyTagOverlay(base, overlay, exists)
		if err != nil {
			return nil, err
		}
		base.Key = key
		result.BaseEmotions[key] = base
		inherit := overlay.InheritSecondary == nil || *overlay.InheritSecondary
		if exists && inherit {
			for label, child := range defaults.secondary {
				if contains(child.Parents, key) {
					if _, ok := result.SecondaryEmotions[label]; !ok {
						result.SecondaryEmotions[label] = child
					}
				}
			}
		}
		if exists && !inherit {
			for label, child := range result.SecondaryEmotions {
				child.Parents = removeString(child.Parents, key)
				result.SecondaryEmotions[label] = child
			}
		}
		for label, childOverlay := range overlay.SecondaryTags {
			if childOverlay.InheritSecondary != nil || len(childOverlay.SecondaryTags) > 0 {
				return nil, errors.New("nested classification taxonomy tags are not supported")
			}
			if err := validateTagKey(label); err != nil {
				return nil, err
			}
			child, builtin := defaults.secondary[label]
			if current, ok := result.SecondaryEmotions[label]; ok {
				child = current
			}
			if !builtin {
				child = EffectiveTag{Key: label, Threshold: result.EmotionThreshold}
			}
			child, err = applyTagOverlay(child, childOverlay, builtin)
			if err != nil {
				return nil, err
			}
			child.Key = label
			if !contains(child.Parents, key) {
				child.Parents = append(child.Parents, key)
				sort.Strings(child.Parents)
			}
			result.SecondaryEmotions[label] = child
		}
	}
	for key, overlay := range file.Classification.Themes.Tags {
		if err := validateTagKey(key); err != nil {
			return nil, err
		}
		base, exists := defaults.themes[key]
		if !exists {
			base = EffectiveTag{Key: key, Threshold: result.ThemeThreshold}
		}
		base, err = applyTagOverlay(base, overlay, exists)
		if err != nil {
			return nil, err
		}
		base.Key = key
		result.Themes[key] = base
		for label, childOverlay := range overlay.SecondaryTags {
			if childOverlay.InheritSecondary != nil || len(childOverlay.SecondaryTags) > 0 {
				return nil, errors.New("nested classification taxonomy tags are not supported")
			}
			if err := validateTagKey(label); err != nil {
				return nil, err
			}
			child, builtin := defaults.themes[label]
			if current, ok := result.Themes[label]; ok {
				child = current
			}
			if !builtin {
				child = EffectiveTag{Key: label, Threshold: result.ThemeThreshold}
			}
			child, err = applyTagOverlay(child, childOverlay, builtin)
			if err != nil {
				return nil, err
			}
			child.Key = label
			if !contains(child.Parents, key) {
				child.Parents = append(child.Parents, key)
				sort.Strings(child.Parents)
			}
			result.Themes[label] = child
		}
	}
	for label, tag := range result.SecondaryEmotions {
		parents := tag.Parents[:0]
		for _, parent := range tag.Parents {
			if _, active := result.BaseEmotions[parent]; active {
				parents = append(parents, parent)
			}
		}
		sort.Strings(parents)
		tag.Parents = parents
		if len(tag.Parents) == 0 && label != "neutral" && label != "calm" && label != "sarcastic" {
			delete(result.SecondaryEmotions, label)
		} else {
			result.SecondaryEmotions[label] = tag
		}
	}
	for label, tag := range result.Themes {
		parents := tag.Parents[:0]
		for _, parent := range tag.Parents {
			if _, active := result.Themes[parent]; active {
				parents = append(parents, parent)
			}
		}
		sort.Strings(parents)
		tag.Parents = parents
		result.Themes[label] = tag
	}
	if len(result.BaseEmotions)+len(result.SecondaryEmotions) > maxEmotionLabels || len(result.Themes) > maxThemeLabels {
		return nil, errors.New("classification taxonomy exceeds its effective label limit")
	}
	if err := validateEffectiveTags(result); err != nil {
		return nil, err
	}
	manifest, err := makeTaxonomyManifest(result)
	if err != nil {
		return nil, err
	}
	result.Manifest, result.Hash = manifest, manifest.Hash
	return result, nil
}

type defaultCatalog struct{ bases, secondary, themes map[string]EffectiveTag }

func defaultTagCatalogs() (defaultCatalog, error) {
	var emotions struct {
		Version string            `json:"version"`
		Bases   map[string]string `json:"base_emotions"`
		Nuances map[string]struct {
			Base        []string `json:"base"`
			RequiresAll bool     `json:"requires_all_base"`
			Description string   `json:"description"`
		} `json:"nuanced_emotions"`
	}
	var themesV2 struct {
		Version string                       `json:"version"`
		Groups  map[string]map[string]string `json:"theme_groups"`
	}
	var themesV3 struct {
		Version string                       `json:"version"`
		Extends string                       `json:"extends"`
		Groups  map[string]map[string]string `json:"theme_groups"`
	}
	if json.Unmarshal(emotionCatalogJSON, &emotions) != nil || json.Unmarshal(themeCatalogV2JSON, &themesV2) != nil || json.Unmarshal(themeCatalogV3JSON, &themesV3) != nil || emotions.Version != "emotions-v2" || themesV2.Version != "themes-v2" || themesV3.Version != "themes-v3" || themesV3.Extends != "themes-v2" {
		return defaultCatalog{}, ErrInvalidArtifact
	}
	c := defaultCatalog{map[string]EffectiveTag{}, map[string]EffectiveTag{}, map[string]EffectiveTag{}}
	for key, description := range emotions.Bases {
		c.bases[key] = EffectiveTag{Key: key, Criteria: TaxonomyCriteria{Classification: description, Query: "The user seeks documents where the author's expressed emotional tone substantially conveys " + key + ": " + description + " This concerns the author's voice, not the user's mood or a topic merely mentioned."}, Threshold: .5}
	}
	for key, item := range emotions.Nuances {
		c.secondary[key] = EffectiveTag{Key: key, Criteria: TaxonomyCriteria{Classification: item.Description, Query: "The user seeks documents whose author's expressed emotional tone substantially conveys " + key + ": " + item.Description + " This concerns the author's voice, not a subject merely mentioned."}, Threshold: .5, Parents: append([]string{}, item.Base...), RequiresAllBase: item.RequiresAll}
	}
	for _, group := range []map[string]map[string]string{themesV2.Groups, themesV3.Groups} {
		for _, labels := range group {
			for key, description := range labels {
				if _, exists := c.themes[key]; exists {
					return defaultCatalog{}, ErrInvalidArtifact
				}
				c.themes[key] = EffectiveTag{Key: key, Criteria: TaxonomyCriteria{Classification: description, Query: "The user seeks documents where this theme is central: " + description + " An incidental mention is not enough."}, Threshold: .5}
			}
		}
	}
	if len(c.bases) != 6 || len(c.secondary) != 32 || len(c.themes) != 114 {
		return defaultCatalog{}, ErrInvalidArtifact
	}
	return c, nil
}

func applyTagOverlay(base EffectiveTag, overlay taxonomyTag, isDefault bool) (EffectiveTag, error) {
	if overlay.Criteria != nil {
		if overlay.Criteria.Classification != "" {
			base.Criteria.Classification = overlay.Criteria.Classification
		}
		if overlay.Criteria.Query != "" {
			base.Criteria.Query = overlay.Criteria.Query
		}
	}
	if overlay.Threshold != nil {
		base.Threshold = *overlay.Threshold
	}
	if overlay.Criteria == nil && !isDefault {
		return base, errors.New("new classification tags require classification and query criteria")
	}
	if !isDefault && (overlay.Criteria.Classification == "" || overlay.Criteria.Query == "") {
		return base, errors.New("new classification tags require classification and query criteria")
	}
	return base, nil
}
func validateTagKey(key string) error {
	if !taxonomyKeyPattern.MatchString(key) {
		return errors.New("classification taxonomy tag key is invalid")
	}
	return nil
}
func validateEffectiveTags(t *EffectiveClassificationTaxonomy) error {
	check := func(tags map[string]EffectiveTag, parents map[string]bool) error {
		for key, tag := range tags {
			if key != tag.Key || validateTagKey(key) != nil || tag.Criteria.Classification == "" || tag.Criteria.Query == "" || utf8.RuneCountInString(tag.Criteria.Classification) > maxTaxonomyCriteriaRunes || utf8.RuneCountInString(tag.Criteria.Query) > maxTaxonomyCriteriaRunes || strings.ContainsAny(tag.Criteria.Classification+tag.Criteria.Query, "\r\n\x00") || tag.Threshold < 0 || tag.Threshold > 1 {
				return fmt.Errorf("classification tag %s has an invalid definition", key)
			}
			for _, p := range tag.Parents {
				if !parents[p] {
					return errors.New("classification tag references an unknown parent")
				}
			}
		}
		return nil
	}
	if err := check(t.BaseEmotions, nil); err != nil {
		return err
	}
	parentKeys := map[string]bool{}
	for k := range t.BaseEmotions {
		parentKeys[k] = true
	}
	for key := range t.SecondaryEmotions {
		if parentKeys[key] {
			return errors.New("emotion primary and secondary labels must be unique")
		}
	}
	if err := check(t.SecondaryEmotions, parentKeys); err != nil {
		return err
	}
	themeKeys := map[string]bool{}
	for key := range t.Themes {
		themeKeys[key] = true
	}
	if err := check(t.Themes, themeKeys); err != nil {
		return err
	}
	return nil
}
func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
func removeString(values []string, value string) []string {
	out := values[:0]
	for _, v := range values {
		if v != value {
			out = append(out, v)
		}
	}
	return out
}

func classificationRunManifest(t *EffectiveClassificationTaxonomy, segments []ClassificationResult, expectedSegmentCount int) TaxonomyManifest {
	manifest := t.Manifest
	manifest.Complete = map[string]map[string]string{"emotions": {}, "themes": {}}
	// Coverage describes the persisted whole run, never just the current HTTP batch.
	if expectedSegmentCount < 1 || len(segments) != expectedSegmentCount {
		return manifest
	}
	secondaryValid := make([]bool, len(segments))
	for i, segment := range segments {
		secondaryWinner, ok := secondaryWinner(t, segment.BaseScores, segment.SecondaryScores)
		secondaryValid[i] = ok && secondaryWinner == segment.SecondaryEmotion
	}
	for key, definition := range manifest.Emotions {
		complete := true
		if _, base := t.BaseEmotions[key]; base {
			for _, segment := range segments {
				if _, scored := segment.BaseScores[key]; !scored {
					complete = false
					break
				}
			}
		} else {
			// Neutral is not a scored candidate. Its fallback status is fully
			// assessed only when every segment has a persisted, valid score map
			// for exactly that segment's eligible candidates.
			for i, segment := range segments {
				if !secondaryValid[i] {
					complete = false
					break
				}
				if key != "neutral" {
					if _, scored := segment.SecondaryScores[key]; !scored {
						complete = false
						break
					}
				}
			}
		}
		if complete {
			manifest.Complete["emotions"][key] = definition
		}
	}
	for key, definition := range manifest.Themes {
		complete := true
		for _, segment := range segments {
			if _, scored := segment.ThemeScores[key]; !scored {
				complete = false
				break
			}
		}
		if complete {
			manifest.Complete["themes"][key] = definition
		}
	}
	return manifest
}

func makeTaxonomyManifest(t *EffectiveClassificationTaxonomy) (TaxonomyManifest, error) {
	manifest := TaxonomyManifest{Version: 1, Emotions: map[string]string{}, Themes: map[string]string{}}
	for key, tag := range t.BaseEmotions {
		manifest.Emotions[key] = definitionHash(tag)
	}
	for key, tag := range t.SecondaryEmotions {
		manifest.Emotions[key] = definitionHash(tag)
	}
	for key, tag := range t.Themes {
		manifest.Themes[key] = definitionHash(tag)
	}
	canonical := classificationTaxonomyCanonicalLines(t)
	digest := sha256.Sum256([]byte(strings.Join(canonical, "\n")))
	manifest.Hash = hex.EncodeToString(digest[:])
	return manifest, nil
}
func canonicalThreshold(value float64) string {
	legacy := fmt.Sprintf("%.6f", value)
	if rounded, err := strconv.ParseFloat(legacy, 64); err == nil && rounded == value {
		return legacy
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func classificationTaxonomyCanonicalLines(t *EffectiveClassificationTaxonomy) []string {
	canonical := []string{fmt.Sprintf("v:%d", 1), "emotion-threshold:" + canonicalThreshold(t.EmotionThreshold), "theme-threshold:" + canonicalThreshold(t.ThemeThreshold), fmt.Sprintf("emotion-gated:%t", t.EmotionGated), fmt.Sprintf("theme-gated:%t", t.ThemeGated)}
	appendTags := func(kind string, tags map[string]EffectiveTag) {
		keys := make([]string, 0, len(tags))
		for key := range tags {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			tag := tags[key]
			canonical = append(canonical, canonicalField(kind+"."+key+".classification", tag.Criteria.Classification), canonicalField(kind+"."+key+".query", tag.Criteria.Query), kind+"."+key+".threshold:"+canonicalThreshold(tag.Threshold))
			parents := append([]string{}, tag.Parents...)
			sort.Strings(parents)
			canonical = append(canonical, kind+"."+key+".parents:"+strings.Join(parents, ","), fmt.Sprintf("%s.%s.requires_all:%t", kind, key, tag.RequiresAllBase))
		}
	}
	appendTags("base", t.BaseEmotions)
	appendTags("secondary", t.SecondaryEmotions)
	appendTags("theme", t.Themes)
	return canonical
}

func canonicalField(key, value string) string {
	return fmt.Sprintf("%d:%s%d:%s", len([]byte(key)), key, len([]byte(value)), value)
}

func definitionHash(tag EffectiveTag) string {
	value := struct {
		Key, Classification, Query string
		Threshold                  float64
		Parents                    []string
		RequiresAll                bool
	}{tag.Key, tag.Criteria.Classification, tag.Criteria.Query, tag.Threshold, append([]string{}, tag.Parents...), tag.RequiresAllBase}
	sort.Strings(value.Parents)
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ConfigFileCandidates exposes only path names for focused tests and safe startup diagnostics.
func ConfigFileCandidates(cwd string) []string {
	return []string{filepath.Join(cwd, "config/classification-taxonomy.example.yaml")}
}
