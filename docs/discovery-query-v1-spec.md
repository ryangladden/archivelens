# Discovery query v1 — draft replacement contract

**Status: proposal only. No new route, config loader, ranking SQL, model integration, migration, or release is implemented by this document.** The existing, separately gated Discovery pilots and `/api/v1/search` are unchanged. This proposal is a replacement direction for general Discovery, not an assertion that the older internal search/cursor design is safe to expose. Reconcile the older Discovery plans and retire obsolete paths deliberately when an implementation is authorized and verified.

The v1 goal is a user-confirmed set of options and the **top 20 documents by checked evidence**. Start with a dropdown form; later an LLM may suggest author and mention options and a decision model may suggest exact/adjacent feeling and theme options. The user must confirm or edit those suggestions **before** the query request. The query endpoint does not call a model or infer missing intent. Show the effective options and every unserved selection to the user.

## Proposed API

Authenticated `POST /api/v1/discovery/query` (a new route, not the current pilot). The request is untrusted, strictly decoded, bounded, and validated against current user permissions and deployed option vocabularies. Names are user-supplied search strings, **not** trusted Person IDs or claims of identity. The server matches them only against currently permitted People and the requesting user's private aliases; a name may match several permitted People. Neither browser nor model supplies SQL, weights, embeddings, permission decisions, evidence IDs, or classification provenance.

```json
{
  "version": "discovery-query-v1",
  "criteria": {
    "authors": { "names": ["Ryan", "Ben"], "relationship_to_user": "brother" },
    "mentions": {
      "names": [],
      "relationship_to_author": null,
      "relationships_to_user": []
    },
    "date": { "min": null, "max": null },
    "feelings": { "exact": "excited", "adjacent": [] },
    "themes": { "exact": null, "adjacent": [] },
    "medium": "script",
    "document_type": "letter",
    "context": ""
  }
}
```

- Names, adjacent labels and mentioned-person relationships-to-user accept zero to many choices, within configured bounds; author relationship-to-user and mention relationship-to-author accept zero or one. Exact feeling and exact theme each accept zero or one. Date bounds, medium, document type and context are optional. `null`, `[]` and empty context mean unrequested. Reject unknown fields, malformed/duplicate entries, invalid taxonomies, an inverted date interval, excessive input and an entirely empty effective request. A request with only unsupported options returns an explicit unavailable/unsupported response, never a success-shaped empty page.
- Name alternatives within a role are OR. The name option and relationship option are **independent evidence**: Ryan or Ben need not be the user's brother. Likewise, the mentioned name and each selected relationship can contribute separately. A card must identify which permitted Person supports each reason; never imply that independently matched options describe the same Person. Each relationship match uses a permitted, directed edge or authorized to-user selection with its correct endpoints. Mention-to-author needs a specific associated author on that document, even if no author option was selected. Pending, missing or revoked Person/edge evidence is unknown, not a match. Permission to see a document does not grant permission to see its People.
- Dates are explicit inclusive `YYYY` or `YYYY-MM-DD` calendar bounds; no relative phrases or inferred day from a year-only source. A known date wholly inside the range earns date points; dates outside, including within five calendar years of a bound, earn zero but **never exclude** the document. Unknown or partially overlapping/imprecise dates are labelled unknown and earn zero; a year-only document date is evaluated as a year interval. A date-only request may qualify documents with known in-range dates.
- `script` means written or typed, not audio. Current storage uses `visual`/`audio`, not `script`; only award script credit where a visual document's text-bearing source can actually be established. Do not treat every visual image as script or an unknown as an incorrect medium. `audio` medium and `audio` document type may appear as future options but are unserved until supported. Existing document types are `letter` and `journal`.
- An unsupported **selected** option is ignored for retrieval/scoring but must be returned as `unserved_criteria` and prominently shown in the UI; do not describe a partial result as answering the whole request. If there is no serviceable option, do not scan the archive. Unavailable classification, embedding, Person, or source reads must not silently turn into verified nonmatches. Operational failures that prevent a truthful top 20 return a safe error with request ID, not false empty results. No query text, private names/IDs, excerpts or provider payloads in logs.

## Candidate and ranking contract

Use a permission-scoped PostgreSQL read snapshot. Form the **union of documents with at least one supported, verified match**, including metadata-only matches when requested. Classify every eligible document against the *selected* options and score it **before** the final `ORDER BY score DESC, document_id ASC LIMIT 20`. The server must verify the entire eligible set is within `max_eligible_documents` (the candidate cap plus one is enough to detect overflow). Overflow returns a clear limit error; never score an arbitrary prefix and call its top 20 the archive's top 20. Recheck response evidence and source links within the same read snapshot. A later source open rechecks current permission. No cursor, stored result window, or exhaustive total is part of v1.

`config/discovery-query-v1.json` is the **proposed, versioned scoring policy**, not yet loaded by the application. Group maxima are: author 20, mention 15, date 5, feeling 15, theme 15, medium 5, document type 5, context 20: **100 points total**. For exact/adjacent support in a group, award the higher applicable tier once (15 exact or 5 adjacent), never both. For each selected author or mention *sub-option* (names as one option; each relationship field as an option), split that group's maximum equally among selected, serviceable sub-options. A matching sub-option earns its share once, regardless of how many alternatives match. A group with only one selected sub-option can earn its full maximum. A verified Person association is separate from a name match; no points for unverified identity or edges. Do not award any group's points multiple times for repeated spans, labels or People. Ties use document ID, not candidate arrival order.

The date earns 5 only wholly in range. Medium and document type each earn 5 for a checked match, zero otherwise. Context may earn up to 20 from a *specified, current, comparable* embedding profile once an exact permission-scoped similarity calculation and the profile's similarity scale are validated. The proposed `.3` cosine threshold is **not a live cutoff**: until validated and implemented, context is unserved (and excluded from the possible-points denominator). An approximate ANN shortlist cannot prove an exact top 20. A context score above a validated threshold needs a documented monotone mapping to 0–20; do not invent a percentage or claim calibrated relevance. Missing/stale evidence remains `unknown`/`unavailable`, not a confirmed nonmatch; if incomplete evidence could change the top 20, fail the entire ranking rather than guessing.

For the response show score **points out of the maxima of serviceable selected groups**, with breakdowns and evidence statuses, not a probability of relevance. For a group with exact and adjacent selections, its possible points are the exact maximum, and adjacent support earns the lower tier if exact does not match. Unserved selections earn nothing and are excluded from the possible-points denominator, but are always disclosed. Return `score_version`, `effective_criteria`, `unserved_criteria`, `candidate_limited: false`, and up to 20 cards with document ID, permitted title, score components and checked source navigation. Only show a quoted passage/page when current span/page evidence supports it. Different passage evidence may independently support different document-level criteria, but never present them as one combined passage. Metadata-only cards have no fabricated excerpt. Do not expose raw private aliases or other People's invisible identities in reasons.

## Implementation and verification boundary

The config must be parsed and validated at startup before it can drive ranking: nonnegative finite weights, each adjacent tier no greater than exact, maximum of group maxima exactly 100, positive bounded limits, and a known version. Pass validated numeric values as SQL parameters; do not interpolate client/model values into SQL. A config change creates a new score version and requires an intentional rollout; it is not a live environment-variable toggle. No implementation or deployment is authorized by merely adding this draft.

Implement and test the dropdown/API with supported relational evidence first, then integrate classification and finally exact context if affordable. Use full-schema PostgreSQL fixtures and test: a best document appearing after 20 weaker candidates; overflow; permission, private-alias, association and relationship revocation; independent Person matches without false identity joins; date precision and unknowns; exact-vs-adjacent precedence; incomplete/stale classification; unsupported audio or context alongside served criteria; no served criteria; source citation and navigation; concurrent change and SQL plan/work measurements. Preserve existing search and working pilots until an explicitly authorized replacement rollout and cleanup.
