# Discovery Phase 1 interpretation probe (not a release gate)

**v8 not evaluated:** these historical probes (including v7 date results) predate
the v8 worker's Go-supplied public relationship vocabulary and separate mapping
proposals. Existing fixtures are spent, and no live v8 model, permission-scoped
relationship lookup or representative quality finding is claimed by the v8
unit tests. The opt-in direct evaluator does not yet inject the Go-supplied
relationship vocabulary; do not treat its output as a production v8 evaluation.

A bounded, **synthetic** live-model probe ran against the Phase 0 example queries
on 2026-11-06. It used the current, uncommitted worker prompt and direct
service-side interpretation code; it did **not** enable the public preview,
read documents or identities, run retrieval, deploy, or alter the database.
Model digests below are truncated identifiers, not evidence of future tag
immutability. Inference was serial on the configured external Ollama endpoint;
medians are rough single-run timings, not a throughput or GPU benchmark.

| Prompt / model (digest prefix) | Queries | Schema-valid outputs | Median per-query seconds | Notable interpretation failures |
| --- | ---: | ---: | ---: | --- |
| Baseline `qwen3.5:9b` (`56671c2ab938`) | 11 | 10 | 4.20 | Empty date object on `last year`; roles swapped or omitted, invented themes/types, one date bound omitted. |
| Baseline `qwen3.5:4b` (`d8b0f5e9760c`) | 6 | 4 | 4.18 | Empty date objects on politics and absolute date; role omissions and invented themes. |
| Revised prompt / empty-date normalization, `qwen3.5:9b` (same digest) | 11 | 11 | 4.23 | Omitted author class for *both* family/relative, omitted author's-wife mention and political theme, omitted `before=1971` from explicit range. |
| Revised prompt / empty-date normalization, `qwen3.5:4b` (same digest) | 6 | 6 | 3.18 | Omitted author class/mention on multiple queries and invented `letter` for written documents; correctly returned both bounds on the tested absolute date. |
| Revised prompt / empty-date normalization, `gemma3:12b` (`b92b218582c5`) | 6 | 6 | 9.99 | Family/relative interpretation worked; omitted grandpa author and author's-wife mention, widened date into unquoted day bounds, invented `journal` for audio. |

The 11-query set covered grandpa/wife, self/decade, politics, both broad family
phrasings, author's wife, Ada, exclusive absolute range, last year, last summer,
and unsupported audio. The six-query subset covered grandpa, politics, relative,
author's wife, absolute range, and audio. The direct worker's schema-valid
output is **not** a correct interpretation. A separate ephemeral Go-side pass
of the revised outputs showed that Go would suppress the unquoted Gemma date,
flag missing Qwen date bounds, missing family/mention roles and political theme,
and prevent unsupported-audio search; no accessible Person ID was supplied.
The Go preview still does not authorize document retrieval. The worker now
normalizes truly empty author/date objects to `null`; it does not manufacture a
Person or an absolute date.

## Isolated Nimble-32k taxonomy-decision pilot

A separate **Python-only** SystemOne probe used the installed `nimble-32k:latest`
tag (digest prefix `5abadd3bdd6e`) with `options.num_ctx=8192` and the
deployed emotion/theme descriptions.
It supplied a small, **manually selected candidate list** (2–5 labels per
query), asked whether the *user requested* each label, and validated numeric
Noul outputs with the worker's existing `read_nouls` function. It did not
classify documents, discover candidates from all 96 themes, call the Go API,
or alter the Discovery endpoint. Values below are decision scores, **not
calibrated probabilities**. Requests ran serially, typically 6–8 seconds;
this is not a production latency benchmark.

| Synthetic query / decision | Initial score | Stricter negative-example prompt | Interpretation |
| --- | ---: | ---: | --- |
| “Written documents about politics” → `political_civic_life` | 0.965 | 0.930 | Correct candidate; correspondence theme stayed below 0.03. |
| “Upset … losing someone” → `anger` / `grieving` / `bereavement` | 0.793 / 0.850 / 0.902 | 0.020 / 0.028 / 0.026 | **Unsafe false positives** initially; explicit counterexamples helped on this query. |
| “Moving with my wife” → `moving_relocation` / `partnership_marriage` | 0.992 / 0.527 | 0.989 / 0.023 | The stricter prompt separated topic from incidental relationship. |
| “Letters by Ada” → correspondence theme | 0.046 | 0.026 | Correctly avoided treating document type as theme. |
| “Letters from last summer” → `nostalgia` | 0.234 | 0.366 | Not a definite positive, but shows the score needs calibration. |
| “Letters expressing anger” → `anger` | 0.995 | 0.992 | Explicit requested emotion recognized. |
| “Letters about mourning a death” → `bereavement` / `grieving` tone | 0.940 / 0.928 | 0.992 / 0.040 | Stricter prompt distinguished subject from author's tone here. |

An **eight-query holdout** with the stricter wording found clear positives for
family life (0.949), staying in touch across distance (0.979), marriage
(0.966), and political protests (0.958), and low scores for “upset” →
anger/sadness (0.007/0.014) and “journals from years ago” → nostalgia
(0.056). It also gave `bereavement` 0.368 for “missing someone” (too
ambiguous to silently accept) **and incorrectly scored `grieving` tone 0.858**
for “letters *about* grieving a loved one's passing.” This remains unsafe if
treated as a definitive emotion request. No threshold has been calibrated;
reusing the document-classification 0.6 threshold would be unjustified.

**Pilot implication:** a decision model may help with a small set of
preselected taxonomy candidates, but should not discover every theme or
confirm emotional tone by itself. Go/worker rules must keep query-intent
classification separate from evidence about a document; exact emotions need
explicit tone cues, themes need requested-subject anchors, uncertain mappings
stay reviewable, and the result needs labeled positive/negative evaluation.
Discovery Go's current `WorkerParser` calls the authenticated Python worker;
only Python contacts Ollama for interpretation. The local Nimble pilot used the
same worker-side provider protocol and **did not wire a new route**.

**Decision:** none of these models/prompt combinations passes Phase 1 accuracy
review. Keep the feature-gated interpretation preview disabled by default and
do not wire Discovery search. Before considering the gate, repeat a larger
annotated evaluation (including paraphrases and negative/ambiguous cases) and
review role, taxonomy and date omissions after Go validation; then decide
whether a parser/prompt redesign or another model is warranted. The probe
results and scripts remain local in `/tmp/archivelens-discovery-benchmark/`;
no document text, private aliases, credentials, or provider response bodies
were used as test cases or written to this document.

## Hybrid interpretation prototype (not accuracy-approved)

The Python worker now asks its focused schema-constrained LLM only for people,
roles, date phrases, types, and semantic context. A separate SystemOne stage
gates explicit subject versus requested author tone, then evaluates **all 96
current theme labels** and/or the six base plus 32 nuanced emotions in batches
of at most 24 questions. This avoids manually choosing candidate labels but
increases latency and multiple-comparison risk. It quotes explicit source
phrases; no phrase or a negative intent gate yields no taxonomy proposals.
Invalid/unavailable decision responses fail the interpretation rather than
silently omit taxonomy. Go revalidates labels, quotes, provider pairs and
available provenance (Ollama digests, or hosted provider identities and Jev's
reported serving version), keeps Person resolution permission-scoped, and
downgrades unapproved exact mappings. Decision scores are neither probabilities nor
permission to score any document. The unused `discovery-score-v2` draft grants
adjacent evidence at most 20% criterion credit, below the 25% topical floor
when adjacent evidence alone is present, rather than the earlier 50% draft.

**Still blocked:** the initial 0.8 intent, 0.85 exact, and 0.6 related decision cutoffs
were uncalibrated pilot settings; the later binary gate now uses Jev's default
0.5 Yes/No cutoff while label settings remain at 0.85/0.6. Unit tests cover bounded complete taxonomy
selection, a negative metadata-only gate, quote preservation, failure
propagation, Go provenance validation, and the score-floor distinction. They
are not representative model-quality, latency, person-role, or document
retrieval tests. The local provider currently reports no installed models, so
no live end-to-end hybrid evaluation was run for this change. Annotated
positive/negative/paraphrase evaluation and actual provider timing are needed
before the Phase 1 gate or preview may be approved. No Discovery search or
retrieval was enabled.

## Hosted OpenAI/Jev Phase 1 prototype

Authorized synthetic tests used `gpt-6-luna` for focused structured extraction
and hosted `jev-latest` for the same intent gate and all deployed taxonomy
candidates. The standalone adapter completed the six earlier queries in
1.5–2.0 seconds each, versus 9.9–86.6 seconds for local Qwen/Nimble. It
correctly returned Ada as author in “Angry letters by Ada” and retained
`letter` for “Letters mentioning Ada from before 1950,” fixing two observed
local-model omissions. “Letters about losing someone” stayed untagged. One
“Angry letters by Ada” run returned no emotion; a repeat returned both exact
`angry` and adjacent `anger` at a gate signal near the provisional 0.8 cutoff.
Jev scored `bereavement` 0.96 for “about grieving a loved one’s passing,”
but the old worker guard suppressed the label; for “about losing someone,”
Jev scored 0.14. These are query-decision signals, not calibrated probabilities
or document evidence. No private documents or private Person candidates were
sent to the hosted services; synthetic user queries were.

The worker's `discovery-interpretation-v3` now defaults to the hosted pair,
retains only an explicit local Ollama pair, and never silently falls back when
credentials or a provider call fail. OpenAI's model alias is **not** described
as an immutable digest; Jev's concrete serving version is checked for drift
between batches. The explicit death phrase “loved one’s passing” is now a
reviewed exact `bereavement` query mapping while ambiguous grief and unspecified
loss remain insufficient. Broad base emotion duplicates are removed when an
exact nuanced emotion was requested. In an integrated (not adapter-only) six-
query hosted probe, all six returned schema-valid interpretations in about
1.9–2.9 seconds; the grief/passing query returned `bereavement`. After the
explicit-phrase and duplicate-base guard changes, a follow-up passing query
returned exact `bereavement` plus adjacent `end_of_life_mortality`, and four
“Angry letters by Ada” repeats yielded exact `angry` on three runs and no
emotion on one. This variance near the content-gate cutoff, plus missing
paraphrase and role/date
coverage, **blocks Phase 1 accuracy approval**. Six additional synthetic
holdouts each returned schema-valid outputs in 1.9–3.1 seconds: “letters from
my relative about politics before 1971” retained the author class, date,
type and politics theme; “letters mentioning the author’s wife about moving”
retained the mentioned-to-author role, type and moving theme; “letters about
grieving” produced no death or tone tag; “journals from last year about
politics” preserved type/theme but left the unanchored relative date null for
Go clarification; “letters about a loved one’s passing” returned exact
bereavement and adjacent end-of-life; “letters mentioning Ada before 1950”
retained mention/date/type. This small hand-chosen set is not representative
precision/recall or stability evaluation. No Go preview was enabled,
no permission-scoped document retrieval was performed, and no release or
deployment took place.

## Binary Yes/No gate at the existing Jev default

The gate now uses `JEV_CLASSIFICATION_YES_THRESHOLD` (default **0.5**) for
binary Yes/No decisions in `discovery-interpretation-v4`, instead of the
preliminary hard-coded 0.8. The effective threshold is recorded in the
worker result and checked by Go. It still
requires a literal subject/tone phrase; taxonomy label proposals retain
separate 0.6 related and 0.85 strong cutoffs, and scores are not probabilities.
The gate prompt itself was not changed as part of this threshold revision.

In a bounded hosted synthetic probe of 14 distinct queries (about 1.9–2.8s
each), `Angry letters by Ada` returned exact `angry`, `Hopeful journals by
Ada` returned exact `hopeful`, and `Letters expressing grief` suggested
adjacent `grieving` and `sadness`. Queries *about* grieving, anger, or feeling
upset did **not** receive an author-tone tag. “Letters by my grandmother Ada”
received no theme/tone, “letters about a loved one’s passing” retained exact
bereavement plus adjacent end-of-life, “letters about losing someone” remained
untagged, and “letters from Ada about politics” retained the author and exact
politics theme. A second eight-run `Angry letters by Ada` repeat returned
exact `angry` in **8/8**, compared with 3/4 at the old 0.8 gate in the
previous probe. This is a tiny synthetic repeat, not a measured error rate.

Observed gaps: “Letters about politics that sound angry,” “Letters in which
Ada grieves,” and “Letters with an angry tone” did not receive tone proposals;
the literal tone-anchor extractor does not currently cover these paraphrases.
“Letters about anger” returned no specific theme (its subject remains in
semantic context). The weaker gate does not address source-phrase recall,
model omissions, permission-filtered retrieval, or later evidence calibration.
No preview, deployment, or search feature was enabled.

## Additional phrasing and reduced Go keyword inference (v5)

The worker's gate now contrasts document-tone phrases (for example “with an
angry tone” or writing “that sounds angry”) with another person's feelings.
Literal source-phrase extraction also recognizes those tone descriptions and
“in which …” subject clauses. Go no longer generates omitted-intent/media/
relative-date clarifications by scanning query keywords. It still verifies
model-proposed term quotes, Person name/role and relationship directions,
taxonomy mappings, and date bounds/hard exclusions; permission-scoped Person
resolution is unchanged. The removed warnings **must not be treated as a
search-readiness grant**. Typed unsupported-medium and relative-date intent,
and a way to review omitted criteria, are open Phase 1/release requirements.

Eight synthetic hosted queries (roughly 1.9–2.9 seconds each) returned:
“letters with an angry tone” → exact `angry`; “letters about politics that
sound angry” → exact `political_civic_life` and `angry`; “letters sounding
angry” → exact `angry`. “Letters in which Ada grieves” produced a **mentioned**
Ada and kept `grieves` as semantic context, not an invented *author* tone;
“letters written by Ada in which she grieves” retained author Ada and semantic
context but no emotion because the pronoun alone does not safely establish
whose voice grieves. “Letters about Ada grieving” also remained a mentioned-
person/semantic query, not an author-tone request. “Letters about grief”
received no unsupported bereavement filter. One query mentioning Ada and
requesting letters “that sound angry” returned a mention plus `angry` tone.
This is a limited pilot, not representative accuracy approval. No preview,
retrieval, deployment, or release was enabled.

## Typed clarification hints (v6, still not accuracy-approved)

The focused LLM now quotes bounded `unsupported_medium_phrases`,
`unresolved_time_phrases` and `self_authorship_phrase` as **warnings**, not
filters. Go verifies every warning against the original query, prevents
unsupported-media/self hints from resolving an author ID, and discards date
filters when any unresolved-time hint exists. Go still does not independently
scan query keywords. Warnings alone cannot form a future edited search request.
The preview remains disabled by default.

An eight-query synthetic hosted probe (about 1.6–2.2 seconds per query)
returned `audio interview` for “An audio interview with Ada”, with no type;
“letters about audio interviews” kept `letter` and received **no unsupported-
medium warning**. “Letters from last year,” “last summer,” and “yesterday”
returned exact time-phrase hints without inferred dates. “Journal entries I
wrote about moving with my wife in the 2020s” returned `I wrote` and `the
2020s` as self/time hints, `journal`, and no date. “Only letters after 1969
and before 1971” retained its literal hard bounds without hints. “Only
interviews of Ada” quoted `interviews` and returned no document type. These
small examples do not establish model recall: a missing hint can still hide
unsupported intent. In the self/decade query the model also placed `wife`
under relationship-to-author instead of relationship-to-user; Go's direction
anchor leaves that unconfirmed, but the omission needs model-quality review.
No private archive content or private Person candidates were sent. No preview,
retrieval, deployment, or search release was enabled.

## Directional-role prompt and reproducible worker-only probe

The focused interpreter now explicitly contrasts “my wife” (relationship to
the searching user) with “the author's wife” (relationship to the document
author), including the case where the user also says “I wrote”. The worker
must not equate self-authorship with a stored self Person or reverse “my”.
Go already requires an anchored direction and leaves an inverted edge
unresolved; a dedicated Go regression test now covers the combined self,
decade and wife query.

`workers/python/tests/fixtures/discovery_phase1_role_eval.json` contains 12
**synthetic** annotated queries with positive and negative roles, unsupported
media and dates. Set `OPENAI_API_KEY` and `JEV_API_KEY` and opt in to the
worker probe with `cd workers/python && python evaluate_discovery_phase1.py`.
Use `--output /path/to/new-private-observations.json` to save the 0600 export
for `cd apps/server && DISCOVERY_PHASE1_EVAL_FILE=/path/to/new-private-observations.json
go test ./internal/discovery -run '^TestPhase1AnnotatedWorkerObservations$' -count=1`
(run each command from the repository root). Delete the export after testing. The Go test runs the same validation service
as the disabled interpretation preview with a **synthetic** Person resolver,
not the database. Neither tool prints raw query text or model output.

In one run of this revised prompt, 12/12 cases and 42/42 selected worker
fields matched; individual requests took about 1.4–5.7 seconds. A subsequent
run also matched all 42 selected worker fields and passed the opt-in
Go-service assertions for all 12 cases. This is a **hand-chosen,
prompt-visible development set**, not a blind holdout or a representative
accuracy estimate. It does not exercise PostgreSQL permissions or revocation;
not all semantic and taxonomy output fields are annotated. Add a separate
blind Go-validated holdout, paraphrases, provider-failure tests and stability
measurements before the Phase 1 gate can close. No preview,
retrieval, deployment or search release was enabled.

## Previously unprobed paraphrase set (one run; not a quality estimate)

`workers/python/tests/fixtures/discovery_phase1_holdout.json` adds nine new
synthetic cases: paraphrased author/mention roles, a possessive family role,
video-as-medium versus video-as-topic, self-authorship with an explicit date,
`last winter`, an author-tone request, and a person's grief as subject. Run
`python evaluate_discovery_phase1.py --set holdout --output /path/to/new-export.json`
from `workers/python`, then run the Go validation test above against that
export. The export records its expected case count so a truncated set cannot
silently pass Go checks. A first, one-shot hosted run matched 35/35 selected
worker fields across 9/9 cases (about 1.4–2.2 seconds per call); all nine
also passed Go-service annotations using the synthetic Person resolver.

This holdout is now **spent**: do not use it to tune the prompt and then call
it an independent accuracy measurement. Neither set tests real archive
permissions, all semantic/taxonomy dimensions, repeats, prompt injection, or
provider timeouts. A separate offline test confirms provider exceptions count
as failures without echoing query text or exception messages; it does not
measure live outage behavior. The preview remains off, and these results do
not authorize retrieval.

## Three-repeat development stability and failure paths

The opt-in probe now accepts `--repeats 1..5` and compares *all* significant
worker interpretation fields, including residual semantic context and
proposed taxonomy labels/matches, against each query's first response. It
ignores free-form reasons. Every repeat is checked against the development
annotations and exported for Go validation. The Go test now fails on worker
annotation mismatches even if Go correctly treats a different quoted phrase
as safe; safety and correct interpretation are separate requirements.

In one sequential **three-repeat** run of the 12-query development set,
124/126 selected worker-field checks matched. There were **two failures**:
the requested unsupported-medium quote in case 8 varied from the expected
full phrase on repeats 2 and 3. Four fields differed from each case's first
response across repeats: that phrase twice, and residual `semantic_query` in
the interview-as-topic case 7 twice. Go's service accepted the 36
worker responses and its *Go-only* selected assertions passed, but that did
**not** erase the two interpretation errors. The combined evaluator now
reports them as failures. A subsequent three-call spot probe per case returned
stable values; it does not invalidate the observed drift. Times for the
three-repeat run were about 1.3–3.6 seconds per query.

Worker HTTP tests now cover simulated provider read timeouts and an overall
interpretation timeout: each returns a safe 503 without echoing the query or
provider URL. The Go worker client also fails closed on cancellation without
exposing details. These are simulated failures; live outage rates, bigger
representative sets and database permission/revocation checks remain open.

## Authenticated replay and first adversarial set

The opt-in Go evaluator now replays captured worker JSON through a local
authenticated HTTP test server and Go's **actual `WorkerParser`**, then the
same validation service used by the disabled preview. Previously it injected
a parsed Go struct and did not exercise the transport decoder or strict
unknown/duplicate-key checks. This remains an in-process synthetic resolver,
not a live worker deployment or PostgreSQL permissions test.

`workers/python/tests/fixtures/discovery_phase1_adversarial.json` adds eight
new synthetic queries covering instruction-like text inside the user's query,
medium-versus-topic inversions, an unsupported kinship term, author/addressee
ambiguity, a relative season with a named author, and another subject-versus-
author-tone case. A single opt-in hosted run (`--set adversarial`) matched
27/27 **selected** worker fields (about 1.8–2.6 seconds each); all eight passed
Go's annotated replay checks. This set is now spent, and its success is not a
prompt-injection security proof or a representative accuracy estimate.
Adversarial strings that also look like genuine user filters can be
indistinguishable from requested criteria; do not assume an empty
clarification list establishes intent safety. A reviewed omission/clarification
contract, broader independently annotated negatives, real permission tests,
and explicit Phase 1 gate review are still required. No preview, retrieval,
deployment or release was enabled.

## Explicit preview coverage boundary

The Go preview now returns `criterion_coverage: "unverified"` and
`search_ready: false` on **every** successful interpretation. These fields are
independent of `clarification_required`: an empty clarification list can mean
that a model omitted a criterion, not that it was understood. Go and API tests
cover both zero-clarification and unresolved-time cases, and the opt-in replay
evaluator checks the fields for each observation. The Go-owned,
`discovery-review-v1` checklist always shows eight categories, each marked
`proposal_present` or `no_proposal` **after** Go drops unsafe proposals.
A user can see which dimensions have no proposal without the API pretending
that the user's intent has been completely identified. This is a fail-closed
product contract, **not** an omission detector, a reviewed search request, or
permission to enable retrieval. The representative-accuracy, omission-review,
permission/revocation and release gates remain open. The full Python worker
suite was run in an ephemeral container with a temporary pytest installation:
212 tests and 24 subtests passed (one warning). Go server tests and worker
syntax checks also passed. `ARCHIVELENS_TEST_DATABASE_URL` was not set, so
real PostgreSQL permission/revocation integration remains unverified.

## Evaluation annotation coverage (not an accuracy estimate)

The opt-in evaluator now reports the **denominator** as well as matches:
there are ten annotatable worker dimensions (author, mentioned people, type,
date, residual semantic context, media/time/self hints, emotion labels and
theme labels). The 12-case development fixture annotates **42 of 120**
possible case/dimension pairs; the nine-case paraphrase set annotates
**35 of 90**; the eight-case adversarial set annotates **27 of 80**.
Thus earlier 42/42, 35/35 and 27/27 figures were agreement on selected
fields, **not** full-interpretation accuracy. Semantic and theme coverage is
especially sparse. The report now includes per-field annotation coverage and
separately counts an unexpected proposal, an omitted proposal, or a wrong
nonempty value when an annotated field differs. Drift remains separately
reported. `--require-full-annotations` rejects incomplete fixtures **before
any model call**; none of the current three development sets qualifies.

The strict option is a necessary guardrail for a future independently
annotated corpus, not a substitute for reviewing the oracle, representative
sampling, Go/permission outcomes or explicit acceptance criteria. All three
sets are spent; do not retroactively fill their missing annotations from
model output and call them blind accuracy measurements.

## Captured UTC query date and bounded calendar suggestions (v7)

Go now captures **one** UTC `reference_date` per interpretation request,
sends it in the authenticated worker request, and supplies it to the focused
model's prompt. The model still quotes the user's original relative phrase
and returns `date=null` for that phrase. Go—not the model—resolves *only*
exact `last year` and `last month` hints to review-only calendar periods and
exclusive bounds, with the same captured reference date in the response.
For `2026-11-06`, these are `2025` and `2026-10` respectively; `last winter`
remains unresolved. The version advanced to `discovery-interpretation-v7` so
historical v6 model evaluations are **not** evidence of v7 accuracy.

Three new synthetic live-model probes returned exact `last year`, `last month`
and `last winter` hints with no model-derived absolute `date`; Go unit/HTTP
tests verify year/month boundaries, UTC freeze, and continued clarification.
These are small functional probes, not representative recall, timezone or
calendar-policy approval. The preview remains off and `search_ready: false`;
a suggestion cannot become a search filter without review. A future saved
search must persist/reuse the same reference date rather than reinterpret
relative phrases on open; a user's local timezone needs a separate contract.

The separate `discovery_phase1_date_eval.json` fixture freezes `2026-11-06`
UTC and annotates **all ten worker dimensions** for eight new synthetic queries,
including `last year`, `last month`, `last winter`, a hard literal date,
named author/mention roles, an unresolved decade, and unsupported audio.
A single opt-in v7 run with `--set date --reference-date 2026-11-06
--require-full-annotations` matched **80/80** worker fields and all eight
Go-replay cases, including expected review-only `2025`/`2026-10` periods.
Individual calls took roughly 1.8–2.5 seconds. The set is now spent: eight
hand-chosen queries are not representative accuracy evidence or timezone
approval. The prompt and calendar contract must not be tuned on this set and
then retested as if it were still blind. Neither the Phase 1 gate nor
retrieval is enabled.

## Stateless date suggestion review

A separate, disabled-by-default `POST /api/v1/discovery/review-date` path now
accepts or rejects a Go-recomputed `last year` or `last month` suggestion.
It requires the original exact quoted phrase and current UTC reference date;
Go rejects client dates/IDs, stale references at day rollover, malformed or
duplicate JSON fields, unauthenticated requests, and password-reset sessions.
The endpoint does not call a provider or Person resolver, persist a decision,
or apply a search filter. Tests cover both decisions, stale 409, unsafe inputs
and safe errors. This is **not** the general correction UI or a future search
confirmation contract; an accepted `selected_date` is review-only and
`search_ready` remains false.

## Narrow user-owned criteria edits

The guarded `POST /api/v1/discovery/review-criteria` now accepts explicit,
bounded user edits for only `letter`/`journal` document type and residual
semantic subject. The caller must opt in to `confirm_user_edit: true`, include
at least one criterion, and reuse the current UTC preview reference date.
Go rejects unknown/duplicate fields, client Person IDs, provider provenance,
unsupported types, stale dates, and control/oversized text. Tests verify
session/password-reset protection, safe errors, no worker or Person lookup,
and `origin: "user_edit"` with `search_ready: false`. There is no durable
edit, general author/taxonomy correction, search route, or grant. An HTTP
integration test now exercises an omitted literal `letter` request end to end:
the model supplies no type and no clarification, the preview checklist shows
`no_proposal`, and the explicit user edit adds `letter` without a second
worker call or a Person lookup. The edit still reports unverified coverage
and is not search-ready. The existing annotation and accuracy gate remains open.

## Explicit, permission-rechecked Person selection

The guarded `POST /api/v1/discovery/review-person` now accepts a user-supplied
canonical Person ID and name for an author or mentioned role; it does not
trust a worker-generated ID. Go verifies that specific pair against the
current user's Person permissions and private aliases with an uncapped,
ID-specific SQL lookup. An ambiguous name with more than two permitted
matches can therefore still be resolved by an explicit user choice. Neither
the selection nor a relationship is persisted, and `search_ready` remains
false. Tests cover malformed IDs/roles, unauthenticated/password-reset paths,
hidden IDs, revocation, safe dependency errors and stale UTC references.
The focused integration test on the existing development PostgreSQL instance
uses only temporary tables and passed after adding a third permitted Ada and
subsequent permission/private-alias revocation checks. It does **not**
authorize document retrieval or confirm a Person relationship.

## Full Go-visible evaluation annotations (preflight only)

An opt-in independently prepared corpus now must annotate all ten worker
dimensions **and** both ordered emotion/theme mapping triples
(`requested_term`, `label`, `exact`/`adjacent`), as well as every Go-visible
review dimension, including
explicit absence and the **exact** set of clarification codes. The Go replay
compares names/roles, all mention relationship directions, taxonomy labels,
calendar and relative suggestions, unsupported-media/time/self phrases,
exact versus adjacent mapping intent and residual context after validation. Tests use only mocked worker output and
check that missing or malformed Go annotations fail **before** any hosted
provider call. No new independent corpus, hosted run, approved threshold,
or accuracy finding was produced by this change.

## Assembled private review drafts (not saved searches)

The opt-in `assemble-review` path requires one explicit
`selected`/`not_requested`/`needs_review` decision for **each** of eight
categories and revalidates user edits, Person IDs, relationship directions,
calendar bounds and taxonomy. Assembly v3 preserves relationship-only
author/mention requests without guessing a Person name or ID, and a quoted
supported relative period without accepting client calendar bounds. Its
review-only period is re-derived from the same frozen UTC date on reopen.
`POST /discovery/reviews` persists the same
user-owned input; `GET` scopes the saved ID to its owner and rechecks the
entire draft and current Person/alias permissions **before** returning the
stored query or identities. It reuses the frozen UTC date on reopen; new saves
must use the current UTC date. Revoked identities and incompatible drafts
return a safe 409, while another user receives 404. Focused service, HTTP,
and temporary-table PostgreSQL tests passed for revocation, private alias,
user isolation, bounded metadata-only listing with same-time cursor ties,
and deletion. Migration 000031 was applied and its table, index, and columns
verified on the existing development database after an explicit request;
the preview was **not enabled during that migration**. Subsequently, after
an explicit build/deploy request, the development API and web were rebuilt
with the gated interpretation-only preview enabled. A synthetic worker smoke
initially failed (422) because the running worker image was stale; after
confirming no jobs were running or accepted, the worker was rebuilt and a
synthetic authenticated v7 OpenAI/Jev request returned 200. This is a
connectivity/contract smoke, **not** a representative model evaluation.
Authenticated review remains non-search-ready. An answered
checklist is a user-supplied attestation, not proof of complete model
coverage: `criterion_coverage: "unverified"` and `search_ready: false` remain.

## User-owned unsupported-medium clarification

The guarded `POST /api/v1/discovery/review-medium` accepts an exact quoted
query phrase and an explicit choice between `unsupported_medium` and
`topic_only`. The former remains blocked; the latter is a user correction of
interpretation, not an automatic subject query or a way to whitelist audio
and interviews. Tests cover word-boundary spoofing, unknown decisions,
injected fields/IDs, authentication/password-reset protections and stale UTC
references. No worker/provider, Person or document retrieval is involved;
there is still no durable, assembled review of all criteria.

## User-owned absolute calendar correction

The guarded `POST /api/v1/discovery/review-date-bounds` now accepts explicit
`before`/`after` calendar bounds and an explicit hard/soft choice, including
omitted absolute dates, without invoking the worker or applying a filter.
Go checks the existing exclusive year/day calendar semantics and also rejects
one-sided bounds with no possible supported date. Tests cover impossible
ranges, invalid leap days and free-form seasons, client-supplied Person/model
fields, authentication/password-reset protections, and stale UTC references.
This is a stateless review artifact, not confirmation of complete user intent
or a date-retrieval authorization. Phase 1 retains the UTC convention.

## User-owned emotion/theme correction

The guarded `POST /api/v1/discovery/review-taxonomy` accepts one explicitly
selected `emotions-v2` or `themes-v2` label and `exact`/`adjacent` intent
mapping. Go verifies catalog membership *for the correct kind* and reports
`origin: "user_edit"`; no model probability, document classification,
relationship or evidence is claimed. Tests cover a mismatched kind/label,
unknown/duplicate JSON fields, forbidden provider scores, authentication,
password-reset protection, safe errors and stale UTC references. This is a
stateless preview correction, not a deployed label-calibration or search gate.

## User-owned relationship intent correction

The guarded `POST /api/v1/discovery/review-relationship` accepts a
user-selected role, direction, and term and normalizes only supported exact
relationships or the versioned broad family class. Conflicting or
unrecognized phrases remain invalid instead of being guessed into a
relationship. Tests cover self-direction, role swaps, ambiguous wording,
client-supplied IDs or class options, authentication/password-reset checks
and stale UTC references. It neither fetches nor confirms a persisted edge;
permission-filtered relationship retrieval remains a later, unapproved gate.

## Permission and alias revocation integration check

The existing *running development* PostgreSQL instance was used to supply
`ARCHIVELENS_TEST_DATABASE_URL` for two focused integration tests. They create
only session-local temporary tables, do not migrate or modify the live
application's persistent tables, and passed: `TestCandidatesRequirePersonPermissionAndPrivateAlias`
and `TestDiscoveryPreviewPrivateAliasRequiresCurrentUsersPersonPermission`.
The latter checks separate users' private aliases and current Person
permissions through the authenticated Go preview route, then rechecks after
permission and alias revocation on later requests. This closes the previously
skipped **preview Person** integration check in this environment, not document
retrieval authorization or a release gate. No services were restarted or
deployed. Do not put the test database credentials in logs, fixtures, or commits.
