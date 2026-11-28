package jobs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultClassificationTaxonomyIdentityAndLimits(t *testing.T) {
	value, err := LoadClassificationTaxonomy("")
	if err != nil {
		t.Fatal(err)
	}
	if value.Hash != "9ac77c03466f67c59bfb040dc43de223ccc66b927c157920b7eceab975ede3f5" {
		t.Fatalf("Go and worker effective taxonomy hashes differ: %s", value.Hash)
	}
	if len(value.BaseEmotions) != 6 || len(value.SecondaryEmotions) != 32 || len(value.Themes) != 114 || !value.EmotionGated || value.ThemeGated {
		t.Fatalf("unexpected default effective taxonomy: bases=%d secondary=%d themes=%d modes=%t/%t", len(value.BaseEmotions), len(value.SecondaryEmotions), len(value.Themes), value.EmotionGated, value.ThemeGated)
	}
}

func TestClassificationTaxonomyHashPreservesSubMicroThresholdPrecision(t *testing.T) {
	load := func(threshold string) *EffectiveClassificationTaxonomy {
		t.Helper()
		path := filepath.Join(t.TempDir(), "taxonomy.yaml")
		content := "version: 1\nclassification:\n  thresholds:\n    emotion: " + threshold + "\n"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		value, err := LoadClassificationTaxonomy(path)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	first := load("0.5000001")
	second := load("0.5000002")
	if first.Hash == second.Hash {
		t.Fatal("taxonomy hashes collided for distinct effective thresholds")
	}
	if first.Hash != "863b0149498e1ed62997119b11eb742ac4c2ad161226f3bcc4abb4075d6fa219" {
		t.Fatalf("Go and Python canonical threshold hash differ: %s", first.Hash)
	}
	loadTag := func(threshold string) *EffectiveClassificationTaxonomy {
		t.Helper()
		path := filepath.Join(t.TempDir(), "taxonomy.yaml")
		content := "version: 1\nclassification:\n  emotions:\n    tags:\n      joy:\n        threshold: " + threshold + "\n"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		value, err := LoadClassificationTaxonomy(path)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	perTagFirst, perTagSecond := loadTag("0.5000001"), loadTag("0.5000002")
	if perTagFirst.Hash == perTagSecond.Hash {
		t.Fatal("taxonomy hashes collided for distinct per-tag thresholds")
	}
	if perTagFirst.Hash != "609d2f31a42b863d2d561bcb3940d22aa87d8fbfc2f25cb4034a43bb2de7281c" {
		t.Fatalf("Go and Python canonical per-tag threshold hash differ: %s", perTagFirst.Hash)
	}
}

func TestClassificationTaxonomyMergeInheritanceAndPerTagThresholds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "taxonomy.yaml")
	content := `version: 1
classification:
  thresholds:
    emotion: 0.6
    theme: 0.4
  emotions:
    include_defaults: false
    gated: true
    tags:
      joy:
        criteria:
          query: "Search for the author's expressed joy."
        threshold: 0.8
        inherit_secondary: true
        secondary_tags:
          delighted:
            criteria:
              classification: "A distinct custom joyful tone."
              query: "Search for the author's expressed delighted tone."
  themes:
    include_defaults: false
    gated: false
    tags:
      conflict:
        criteria:
          classification: "Conflict is central to the document."
          query: "Search for documents centrally about conflict."
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	value, err := LoadClassificationTaxonomy(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(value.BaseEmotions) != 1 || value.BaseEmotions["joy"].Threshold != .8 || value.BaseEmotions["joy"].Criteria.Classification == "" || value.BaseEmotions["joy"].Criteria.Query != "Search for the author's expressed joy." {
		t.Fatalf("built-in field fallback or override failed: %#v", value.BaseEmotions)
	}
	if _, ok := value.BaseEmotions["sadness"]; ok {
		t.Fatal("include_defaults=false retained an unconfigured default")
	}
	if _, ok := value.SecondaryEmotions["happy"]; !ok {
		t.Fatal("inherit_secondary=true did not merge built-in children")
	}
	if neutral, ok := value.SecondaryEmotions["neutral"]; !ok || len(neutral.Parents) != 0 {
		t.Fatalf("disabled defaults removed or parent-gated the reserved neutral fallback: %#v", neutral)
	}
	if value.SecondaryEmotions["delighted"].Threshold != .6 || len(value.SecondaryEmotions["delighted"].Parents) != 1 || value.SecondaryEmotions["delighted"].Parents[0] != "joy" {
		t.Fatalf("custom child did not inherit its category threshold and parent: %#v", value.SecondaryEmotions["delighted"])
	}
	if len(value.Themes) != 1 || value.Themes["conflict"].Threshold != .4 || value.ThemeGated {
		t.Fatalf("theme override/defaults mismatch: %#v", value.Themes)
	}
	if _, ok := value.Manifest.Emotions["delighted"]; !ok {
		t.Fatal("manifest omitted custom emotion label")
	}
}

func TestClassificationTaxonomyRejectsInvalidCustomAndDuplicateDefinitions(t *testing.T) {
	for name, content := range map[string]string{
		"missing-query": `version: 1
classification:
  emotions:
    tags:
      invented:
        criteria:
          classification: "A tone."
`,
		"duplicate-key": "version: 1\nclassification:\n  emotions: {}\n  emotions: {}\n",
		"invalid-threshold": `version: 1
classification:
  thresholds:
    theme: 1.2
`,
		"nested-secondary-tags": `version: 1
classification:
  themes:
    tags:
      parent:
        criteria:
          classification: "Parent."
          query: "Search parent."
        secondary_tags:
          child:
            criteria:
              classification: "Child."
              query: "Search child."
            secondary_tags:
              grandchild:
                criteria:
                  classification: "Grandchild."
                  query: "Search grandchild."
`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "taxonomy.yaml")
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadClassificationTaxonomy(path); err == nil {
				t.Fatal("invalid taxonomy was accepted")
			}
		})
	}
}
