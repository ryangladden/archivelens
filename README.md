# Archive Lens

**Find the story. Keep the source.**

Letters, journals, photographs, scans, and PDFs can hold connections that are difficult to find by browsing folders or searching for exact words. Archive Lens brings narrative documents into one searchable archive, helping you explore what they say while keeping every discovery connected to its original source.

## From source to discovery

**Bring your documents together.** Upload images, PDFs, and supported text documents. Archive Lens preserves the originals and creates reviewable text, with page-aware extraction for PDFs and OCR where text must be read from an image.

**Make the archive your own.** Connect documents to the People who wrote them or appear in them. Review suggested corrections and associations, edit text where you have permission, and retain earlier processing versions rather than losing the record of what changed.

**Search with context.** Find exact phrases, broaden a search for similar wording, or look for semantically related passages. A separately gated Discovery experience lets you confirm criteria—including People, dates, feelings, themes, and passage context—before ranking documents by checked evidence. Results link back to supporting passages and source pages; scores are points, **not** claims of how relevant a document is.

## Built around trust

- **You stay in control.** Machine-produced text and suggestions are reviewable; they do not silently replace your edits or assign a Person.
- **Evidence stays connected.** Search results cite current, checked source material instead of inventing a passage or page.
- **Access matters.** Document and Person permissions are enforced by the API and retrieval queries. Seeing a document does not automatically reveal every Person connected to it.
- **Your deployment, your provider choices.** Archive Lens is self-hostable. Document storage and processing are part of your stack; model providers are configurable and may be external. Check provider settings before sending potentially personal query text to a hosted service.

## Where the project stands

Archive Lens is in active development. Document processing, review, and exact/fuzzy/semantic search are available. Confirmed Discovery search and LLM-assisted criteria entry are separately gated; availability depends on the deployment. Assisted proposals require user review and explicit confirmation before any document search. Older Discovery pilots are separate from this search; there is no general automatic `/api/v1/discovery/search` release. See [current status and roadmap](docs/current-status-roadmap.md) for the implementation boundary.

**Interested in trying or building on Archive Lens?** Start with the [product overview](docs/product-overview.md) and [documentation map](docs/overview.md). For setup, configuration, and upgrades, see the [deployment guide](docs/deployment.md). Contributors should read [AGENTS.md](AGENTS.md) and the component guides for the [Go API](apps/server/README.md), [web app](apps/web/README.md), and [Python worker](workers/python/README.md).
