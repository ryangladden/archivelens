# Discovery Phase 0 acceptance examples

**Contract fixtures, not executable model prompts or measured model output.**
The deployed labels are `emotions-v2` and the additive `themes-v3` catalog (which preserves `themes-v2`) under `workers/python/archive_worker/taxonomies`, rechecked by Go. Current document
types are `letter` and `journal`; visual processing only is supported. Person
relationship values come from the Go Person vocabulary and the versioned broad
family class. The [historical query prompt](query-prompt.md) has deliberately
obsolete enums/examples; **never** paste its JSON into the worker or tests.

These examples give safe *expected interpretation constraints* for later
annotated-query tests, not a promise that an unbenchmarked model produces them.
Omitted names/IDs remain unresolved. `exact`/`adjacent` describe interpretation
mapping; only current, authorized document evidence can verify a result.

| User query | Safe validated interpretation | Forbidden inference / future retrieval check |
| --- | --- | --- |
| “An upset letter by my grandpa to his wife about losing someone” | Type `letter`; author relationship **to user** retains raw “my grandpa” (`unresolved` under today's exact Go normalizer until the reviewer corrects it to supported `grandfather`); mentioned relationship **to author** = `wife` only after a direction-aware review/parser confirms “his” refers to that author (current Phase 1 preview conservatively leaves it unresolved); residual semantic topic “upset about losing someone.” | Do not add `great_grandfather`, infer that the author's wife is the user's grandmother, or turn “upset” into confirmed `angry`/`sad`. Losing someone is not necessarily death: `bereavement` requires supported evidence, not a guessed exact theme. No Person ID without a uniquely permitted match. The colloquial `grandpa` → `grandfather` mapping needs an explicit, versioned rule and tests before automatic normalization. |
| “Journal entries I wrote about moving with my wife in the 2020s” | Type `journal`; an exact worker-quoted `self_authorship_phrase` plus the Go-owned “I wrote” cue can offer the user's explicitly selected and currently accessible self Person as a review-only author candidate (there is **no supported stored `self` relationship**); without that designation the self identity remains unavailable; mentioned relationship **to user** = `wife` and **to author** = `wife` only if the query actually establishes both directions; `excited` only if explicitly requested; date *including* 2020–2029 can be `after=2019`, `before=2030` with exclusive year bounds **only after a Go-owned decade parser is implemented** (the Phase 1 preview can return an exact quoted `unresolved_time_phrases` hint); possible theme `moving_relocation` when the query expressly asks about moving. | Do not manufacture a self Person record, infer a confirmed author, treat unreviewed mentions as associations, or turn a year-only date into a day. If no emotion was requested, omit `excited`. |
| “Written documents about politics” | Residual topic “politics”; the only applicable deployed theme is `political_civic_life` (exact political concept, subject to later classification). Do not add an exclusive document-type filter from “written.” | `politics_and_goverment` from the old prompt is misspelled and unsupported. Do not expand to `elections`, `letter`, `journal`, `email`, or `note` without an explicit user request. |
| “Letters from a relative” / “Letters from a family member” | Type `letter`; author relationship **to user** = versioned `family` class. | Both phrases use identical `family-relationships-v1` values. A class does not identify or confirm an author. Inaccessible Persons never enter the class candidate set. |
| “Letters mentioning the author's wife” | Mention relationship **to a specific document author** = `wife`. | Never invert the edge or assume wife **to the searching user**; multiple authors require a matching permitted author–mention edge. |
| “Letters by Ada” when two accessible Persons share the name, and one hidden Person has a private alias “Ada” | Author name `Ada`; status `ambiguous` with no Person ID for the two accessible candidates. | The hidden alias cannot affect ambiguity, provide an ID, or enter the retrieval limit. User edits may select a Person only after reauthorization. |
| “Only letters after 1969 and before 1971” | Type `letter`; `after=1969`, `before=1971`, `hard=true`; only entire known dates within 1970 can qualify. | A missing or partly overlapping date cannot be a proven hard match. A year-only date is not fabricated from current day-precision/null storage. |
| “Letters from last year” with a captured UTC reference date in 2026 | Show the Go-suggested `2025` calendar period and `after=2024`, `before=2026` exclusive bounds against the captured UTC reference date, for review only. | The Phase 1 preview now sends a captured UTC `reference_date` to the worker. If the worker quotes `last year`, Go proposes a deterministic interval but suppresses any model-proposed date filter. Without a worker hint Go no longer scans date keywords, so a later search must independently check unresolved time intent. It must not silently invent a current year or reevaluate a saved result on open. |
| “Letters from last summer” without hemisphere/calendar context | Preserve `unresolved_date` and ask for clarification. | Never guess a season, southern/northern hemisphere, or a date from the model's clock. |
| “An audio interview with John about his in-laws” | Unsupported medium/type; ask for a supported query or defer until audio and speaker-role contracts exist. | Current `interview`/`audio` are **not** document types or supported media in Discovery. When the worker quotes a requested unsupported medium, Go flags `unsupported_medium` and withholds author-ID resolution; Go does not independently infer media intent from keywords. A future search must not silently reclassify John as an author or search visual letters/journals as though they were interviews. |

**Cross-page result fixture:** one authorized current passage links to pages 2 and
5, another shown passage links to page 20. The response supplies
`matching_page_ranges` for 2, 5, 20 only, not 2–20 or every document page;
one best coherent passage supplies topical credit. Unshown/old-revision or
inaccessible segments/pages cannot increase score or coverage. A metadata-only
result supplies no passage, snippet, or page 1.

**Rollout requirement:** actual Phase 1 interpretation quality on these queries
must be reviewed as a separate, explicitly authorized representative model
check. Passing schema/unit tests does not establish it. The search API remains
gated by [Phase 0/1 and retrieval authorization checks](discovery-search-plan.md).
