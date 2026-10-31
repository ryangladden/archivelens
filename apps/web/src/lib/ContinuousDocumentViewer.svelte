<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { continuousReferenceRange, continuousSuggestionRange } from './continuous-person-reference.ts';
  import type { DocumentSuggestion, PersonTagDraft, TranscriptionSpan } from './api.ts';
  import type { PersonMenuAnchor } from './person-menu-position.ts';

  export let url: string;
  export let spans: TranscriptionSpan[] = [];
  export let normalizationVersionId = '';
  export let referenceId = '';
  export let referenceRequest = 0;
  export let suggestions: DocumentSuggestion[] = [];
  export let canTag = false;
  export let onTagSelection: (draft: PersonTagDraft, anchor: PersonMenuAnchor) => void = () => {};
  export let onSuggestionOpen: (suggestion: DocumentSuggestion, anchor: PersonMenuAnchor) => void = () => {};
  export let onPersonOpen: (personId: string) => void = () => {};

  let content = '';
  let error = '';
  let loading = true;
  let textScale = 1;
  let dark = false;
  let frame: HTMLIFrameElement;

  $: if (referenceId && referenceRequest && frame && content) void tick().then(() => requestAnimationFrame(navigateReference));
  $: if (frame && content && suggestions) void tick().then(() => requestAnimationFrame(renderHighlights));

  function rangeForSuggestion(doc: Document, suggestion: DocumentSuggestion, allowProposed = false): Range | null {
    if (!doc.body) return null;
    const span = spans.find((item) => item.id === suggestion.span_id);
    if (!span) return null;
    const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT);
    const nodes: Text[] = [];
    let node: Node | null;
    while ((node = walker.nextNode())) if (node instanceof Text && !node.parentElement?.closest('.archive-person-highlight')) nodes.push(node);
    const text = nodes.map((item) => item.data).join('');
    const indices = allowProposed ? continuousSuggestionRange(text, span, suggestion) : continuousReferenceRange(text, span, suggestion);
    if (!indices) return null;
    let position = 0;
    let first: { node: Text; offset: number } | null = null;
    let last: { node: Text; offset: number } | null = null;
    for (const item of nodes) {
      if (!first && indices.start >= position && indices.start < position + item.length) first = { node: item, offset: indices.start - position };
      if (indices.end > position && indices.end <= position + item.length) { last = { node: item, offset: indices.end - position }; break; }
      position += item.length;
    }
    if (!first || !last) return null;
    const range = doc.createRange();
    range.setStart(first.node, first.offset); range.setEnd(last.node, last.offset);
    return range;
  }

  function navigateReference() {
    const doc = frame?.contentDocument;
    const suggestion = suggestions.find((item) => item.id === referenceId && item.state === 'accepted');
    if (!doc || !suggestion) return;
    const range = rangeForSuggestion(doc, suggestion);
    if (!range) return;
    const rect = range.getBoundingClientRect();
    frame.contentWindow?.scrollBy({ top: rect.top - frame.clientHeight / 2, behavior: 'smooth' });
    const selection = doc.getSelection();
    selection?.removeAllRanges(); selection?.addRange(range);
  }

  function renderHighlights() {
    const doc = frame?.contentDocument;
    if (!doc?.body) return;
    doc.querySelectorAll('.archive-person-highlight').forEach((item) => item.remove());
    for (const suggestion of suggestions) {
      if (suggestion.type !== 'person' || (suggestion.state !== 'accepted' && (suggestion.state !== 'proposed' || !canTag))) continue;
      const range = rangeForSuggestion(doc, suggestion, true);
      if (!range) continue;
      for (const rect of range.getClientRects()) {
        if (!rect.width || !rect.height) continue;
        const button = doc.createElement('button');
        button.type = 'button';
        button.className = 'archive-person-highlight';
        button.setAttribute('aria-label', suggestion.state === 'accepted' ? `View tagged Person: ${suggestion.original_text}` : `Tag suggested Person: ${suggestion.original_text}`);
        button.style.cssText = `position:absolute;z-index:2;left:${rect.left + (frame.contentWindow?.scrollX ?? 0)}px;top:${rect.top + (frame.contentWindow?.scrollY ?? 0)}px;width:${rect.width}px;height:${rect.height}px;border:0;padding:0;cursor:pointer;background:${suggestion.state === 'accepted' ? 'rgba(63,133,224,.25)' : 'rgba(242,150,55,.35)'};box-shadow:inset 0 -2px ${suggestion.state === 'accepted' ? '#2870c7' : '#df7d18'};`;
        const anchor = (): PersonMenuAnchor => { const bounds = button.getBoundingClientRect(); const frameBounds = frame.getBoundingClientRect(); return { left: frameBounds.left + bounds.left, top: frameBounds.top + bounds.top, right: frameBounds.left + bounds.right, bottom: frameBounds.top + bounds.bottom }; };
        const open = () => suggestion.state === 'accepted' && suggestion.person_id ? onPersonOpen(suggestion.person_id) : onSuggestionOpen(suggestion, anchor());
        button.onclick = open;
        button.oncontextmenu = (event) => { event.preventDefault(); event.stopPropagation(); open(); };
        doc.body.appendChild(button);
      }
    }
  }

  function frameLoaded() {
    const doc = frame?.contentDocument;
    if (!doc) return;
    renderHighlights();
    navigateReference();
    if (!canTag) return;
    doc.addEventListener('contextmenu', (event) => {
      const selection = doc.getSelection();
      const text = selection?.toString().trim() ?? '';
      if (!text || Array.from(text).length > 200 || /[\\r\\n]/u.test(text) || !normalizationVersionId) return;
      const matches = spans.flatMap((span) => {
        const content = span.normalized_content ?? span.content;
        const offset = content.indexOf(text);
        return offset >= 0 && offset === content.lastIndexOf(text) ? [{ span, offset: Array.from(content.slice(0, offset)).length }] : [];
      });
      if (matches.length !== 1) return;
      event.preventDefault();
      const rect = selection?.rangeCount ? selection.getRangeAt(0).getBoundingClientRect() : null;
      const frameRect = frame.getBoundingClientRect();
      const anchor = rect && rect.width && rect.height ? { left: frameRect.left + rect.left, top: frameRect.top + rect.top, right: frameRect.left + rect.right, bottom: frameRect.top + rect.bottom }
        : { left: frameRect.left + event.clientX, top: frameRect.top + event.clientY, right: frameRect.left + event.clientX, bottom: frameRect.top + event.clientY };
      onTagSelection({ normalization_version_id: normalizationVersionId, span_id: matches[0].span.id, content_offset: matches[0].offset, original_text: text }, anchor);
    });
  }

  onMount(() => {
    const controller = new AbortController();
    const root = document.documentElement;
    const updateTheme = () => dark = root.dataset.theme === 'dark';
    updateTheme();
    const observer = new MutationObserver(updateTheme);
    observer.observe(root, { attributes: true, attributeFilter: ['data-theme'] });
    void (async () => {
      try {
        const response = await fetch(url, { signal: controller.signal });
        if (!response.ok) throw new Error('continuous artifact unavailable');
        content = await response.text();
      } catch {
        if (!controller.signal.aborted) error = 'The document text could not be opened. Please try again later.';
      } finally {
        if (!controller.signal.aborted) loading = false;
      }
    })();
    return () => { controller.abort(); observer.disconnect(); };
  });

  $: source = `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; connect-src 'none'; form-action 'none'; base-uri 'none'"><style>
    :root { color-scheme: ${dark ? 'dark' : 'light'}; font-family: Georgia, serif; font-size: ${Math.round(textScale * 18)}px; line-height: 1.65; color: ${dark ? '#f3f0e8' : '#263a31'}; background: ${dark ? '#171d19' : '#fffdfa'}; }
    body { max-width: 78ch; margin: 0 auto; padding: 2.5rem 3rem 5rem; overflow-wrap: anywhere; }
    h1,h2,h3,h4,h5,h6 { line-height: 1.25; margin: 1.5em 0 .5em; }
    p,ul,ol,blockquote,pre,table { margin: 0 0 1em; }
    pre { white-space: pre-wrap; font-family: inherit; }
    code { white-space: pre-wrap; }
    blockquote { border-left: 3px solid ${dark ? '#668f76' : '#729580'}; padding-left: 1.2em; margin-left: 0; }
    table { border-collapse: collapse; max-width: 100%; display: block; overflow-x: auto; }
    th,td { border: 1px solid ${dark ? '#4c5b51' : '#d4d9d0'}; padding: .4em .7em; }
    hr { border: 0; border-top: 1px solid ${dark ? '#4c5b51' : '#d4d9d0'}; }
    @media (max-width: 650px) { body { padding: 1.5rem; } }
  </style></head><body>${content}</body></html>`;
</script>

<section class="continuous-viewer" aria-label="Continuous document viewer">
  <div class="continuous-toolbar"><span>Continuous view</span><div class="size-controls" aria-label="Text size"><button type="button" aria-label="Decrease text size" disabled={textScale <= .75} onclick={() => textScale = Math.max(.75, textScale - .125)}>A−</button><span>{Math.round(textScale * 100)}%</span><button type="button" aria-label="Increase text size" disabled={textScale >= 1.75} onclick={() => textScale = Math.min(1.75, textScale + .125)}>A+</button></div></div>
  {#if loading}<p class="viewer-status muted">Loading document text…</p>{:else if error}<p class="viewer-status form-message error" role="alert">{error}</p>{:else}<iframe bind:this={frame} title="Document text" sandbox="allow-same-origin" srcdoc={source} onload={frameLoaded}></iframe>{/if}
</section>

<style>
  .continuous-viewer { min-height: 0; height: 100%; display: flex; flex-direction: column; border: 1px solid var(--line); border-radius: 1rem; overflow: hidden; background: var(--paper); }
  .continuous-toolbar { flex: 0 0 auto; display: flex; align-items: center; justify-content: space-between; gap: 1rem; padding: .55rem .8rem; border-bottom: 1px solid var(--line); color: var(--ink); font-size: .85rem; font-weight: 700; }
  .size-controls { display: flex; align-items: center; gap: .35rem; }
  .size-controls span { min-width: 3.3rem; text-align: center; font-variant-numeric: tabular-nums; }
  button { min-width: 2.2rem; min-height: 2.1rem; padding: .35rem .6rem; border: 1px solid var(--line); border-radius: .5rem; background: var(--paper); color: var(--ink); }
  button:disabled { opacity: .45; }
  iframe { flex: 1; width: 100%; min-height: 0; border: 0; background: var(--paper); }
  .viewer-status { padding: 1rem; }
</style>
