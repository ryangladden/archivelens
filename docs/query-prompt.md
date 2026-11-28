**Historical draft; superseded by the [Discovery plan](discovery-search-plan.md),
[result contract](discovery-result-contract.md), and [current acceptance
examples](discovery-phase0-examples.md).** The preliminary service-only parser
does **not** use this prompt. This page preserves an obsolete example for
comparison; do not copy its JSON or lists into code or tests.

The Phase 0 reconciliation found concrete unsafe differences: the old emotion
list contains unsupported labels (`confused`, `worried`); its theme list
contains obsolete labels and a misspelled `politics_and_goverment` (deployed
vocabulary has `political_civic_life`); `self` and `cousin` are not supported
stored relationships; `audio`, `interview`, `email`, and `note` are not current
document types. Its sample “grandpa” guesses `great-grandfather` and a wife's
relationship **to the user** without evidence, silently infers emotions and
several themes, and conflates speaker and author. Its output shape and inclusive
date examples are incompatible with current role/direction and exclusive-bound
contracts. Current labels must come from deployed `emotions-v2` / `themes-v3`
catalogs, relationships from the Go Person vocabulary, and document types
from `letter` / `journal`. Read the linked acceptance examples before adding
a public route. Everything below remains **historical and intentionally
unreconciled** so mistakes are visible rather than silently normalized.

Interpret a user's query about narrative or biographical documents to extract information to pass to an API to query for documents that fit the specified criteria. The user may not specify all information for the query, so only fill in information that the user provides.

Interpret/extract the following information:

1. Author
2. Author's relationship to the user
3. Individuals mentioned in the document, their relationship to the user, and the relationship to the author
4. Emotion(s) expressed in the document
5. Themes demonstrated in the document.
6. Time range of the documents
7. Document type(s)

Emotions, themes, relationships, and document type **must** be matched to enums specified below. You may use several if necessary or appropriate.

Emotions:

```json
[
  "affectionate",
  "angry",
  "confused",
  "content",
  "curious",
  "determined",
  "disappointed",
  "discouraged",
  "embarrassed",
  "excited",
  "fearful",
  "frustrated",
  "grateful",
  "grieving",
  "guilty",
  "happy",
  "hopeful",
  "humorous",
  "lonely",
  "mixed",
  "nervous",
  "neutral",
  "nostalgic",
  "proud",
  "reflective",
  "regretful",
  "relieved",
  "sad",
  "surprised",
  "sympathetic",
  "worried"
]
```

Themes:

```json
[
  "aging",
  "agriculture",
  "ancestry",
  "animals",
  "arts_and_crafts",
  "birth_and_pregnancy",
  "business",
  "caregiving",
  "celebration",
  "childhood",
  "civic_life",
  "civil_rights",
  "clothing_and_appearance",
  "combat",
  "communication",
  "community",
  "conflict",
  "correspondence",
  "culture",
  "daily_life",
  "death_and_loss",
  "decision_making",
  "disability",
  "discrimination",
  "economic_events",
  "education",
  "elections",
  "emigration",
  "environment",
  "exploration",
  "failure_and_setbacks",
  "family",
  "family_story",
  "family_traditions",
  "finances",
  "food_and_cooking",
  "friendship",
  "funeral_and_memorial",
  "genealogy_and_family_history",
  "generational_change",
  "grief",
  "hardship",
  "health",
  "heritage",
  "historical_events",
  "home_and_household",
  "home_front",
  "identity",
  "illness",
  "immigration",
  "industry_and_labor",
  "inheritance",
  "injury",
  "language",
  "law_and_justice",
  "learning_and_skills",
  "legacy",
  "leisure_and_recreation",
  "life_lessons",
  "literature_and_reading",
  "local_history",
  "marriage",
  "medical_care",
  "memory_and_reflection",
  "mental_health",
  "migration",
  "military_service",
  "missionary_service",
  "music",
  "natural_disaster",
  "nature",
  "news_and_current_events",
  "parenthood",
  "personal_growth",
  "plans_and_aspirations",
  "politics_and_government",
  "poverty",
  "public_health",
  "reconciliation",
  "religion",
  "religious_community",
  "relocation",
  "resilience",
  "retirement",
  "reunion",
  "romance",
  "rural_life",
  "school_life",
  "separation",
  "social_issues",
  "spirituality",
  "success_and_achievement",
  "survival",
  "technology",
  "transportation",
  "transportation_change",
  "travel",
  "unemployment",
  "urban_life",
  "values_and_beliefs",
  "veteran_experience",
  "war_and_military",
  "wealth_and_property",
  "weather",
  "work"
]
```

Relationships:

```json
[
  "self",
  "husband",
  "wife",
  "partner",
  "fiancé",
  "fiancée",
  "boyfriend",
  "girlfriend",
  "ex-husband",
  "ex-wife",
  "ex-partner",
  "mother",
  "father",
  "stepmother",
  "stepfather",
  "foster mother",
  "foster father",
  "adoptive mother",
  "adoptive father",
  "son",
  "daughter",
  "stepson",
  "stepdaughter",
  "foster son",
  "foster daughter",
  "adopted son",
  "adopted daughter",
  "brother",
  "sister",
  "stepbrother",
  "stepsister",
  "half-brother",
  "half-sister",
  "foster brother",
  "foster sister",
  "grandmother",
  "grandfather",
  "grandson",
  "granddaughter",
  "great-grandmother",
  "great-grandfather",
  "great-grandson",
  "great-granddaughter",
  "aunt",
  "uncle",
  "cousin",
  "niece",
  "nephew",
  "great-aunt",
  "great-uncle",
  "great-niece",
  "great-nephew",
  "mother-in-law",
  "father-in-law",
  "son-in-law",
  "daughter-in-law",
  "brother-in-law",
  "sister-in-law",
  "guardian",
  "ward",
  "friend",
  "best friend",
  "family friend",
  "childhood friend",
  "acquaintance",
  "roommate",
  "neighbor",
  "coworker",
  "boss",
  "employee",
  "business partner",
  "client",
  "teacher",
  "professor",
  "student",
  "classmate",
  "mentor",
  "coach",
  "teammate",
  "caregiver",
  "religious leader",
  "landlord",
  "tenant"
]
```

Document types:

```json
[
  "letter",
  "journal",
  "email",
  "interview",
  "audio",
  "memoir",
  "note",
  "speech",
  "article",
  "essay"
]
```

Output the following format:

```json
{
    "author": {
        "name": string | none,
        "relation_to_user": string[] from relationships list default [],
    }
    "mentioned": [
        {
            "name": string | none,
            "relationship_to_author": string[] from relationships list default [],
            "relation_to_user": string[] from relationships list default []
        },
        {
            ...
        }
    ]
    "emotions": string[] | none from emotions list,
    "themes": string[] | none from themes list,
    "document_type": string[] | none from document type list,
    "date_range": {
        "from": Date() | none,
        "to": Date() | none
    }
}
```

Example queries and the expected output:

USER: Find an upset letter written by my grandpa to his wife that talks about losing someone
OUTPUT:

```json
{
    "author": {
        "relation_to_user": ["grandfather", "great-grandfather"],
    }
    "mentioned": [
        {
            "relationship_to_author": ["wife"],
            "relation_to_user": ["grandmother", "great-grandmother"]
        }
    ]
    "emotions": ["angry", "sad", "frustrated"],
    "themes": ["death_and_loss", "grief", "hardship"],
    "document_type": ["letter"],
}
```

USER: I'm looking for an journal entry that I wrote where I was really excited about moving somewhere new with my wife during the 2020s
OUTPUT:

```json
{
    "author": {
        "relation_to_user": ["self"],
    }
    "mentioned": [
        {
            "relationship_to_author": ["wife"],
            "relation_to_user": ["wife"]
        }
    ]
    "emotions": ["excited"],
    "themes": ["migration", "relocation", "emigration", "home_and_household"],
    "document_type": ["journal"],
    "date_range": {
        "from": 2020-01-01,
        "to": 2029-12-31
    }
}
```

USER: Find a written document talking about politics
OUTPUT:

```json
{
  "themes": ["politics_and_goverment", "elections"],
  "document_type": ["journal", "letter", "email", "note"]
}
```

USER: I want an audio or interview of John talking about overcoming difficult situations with his in-laws.
OUTPUT:

```json
{
    "author": {
        "name": "John"
    }
    "mentioned": [
        {
            "relationship_to_author": ["mother-in-law", "father-in-law", "son-in-law", "daughter-in-law", "brother-in-law", "sister-in-law"],
        },
    ]
    "themes": ["family", "hadrship", "reconcilation"],
    "document_type": ["audio", "interview", "speech"],
}
```
