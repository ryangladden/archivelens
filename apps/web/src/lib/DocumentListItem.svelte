<script lang="ts">
  import type { Document } from './api.ts';
  import { documentStatusLabel } from './document-list-presenter.ts';
  import { formatDocumentDate } from './document-metadata-presenter.ts';

  type Badge = { label: string; state: 'matched' | 'not_matched' | 'unknown' };
  let {
    document,
    title,
    href,
    thumbnailUrl,
    authorPortraitUrls = {},
    badges = [],
    scorePercent,
    pages = []
  }: {
    document: Document | null;
    title: string;
    href: string;
    thumbnailUrl?: string;
    authorPortraitUrls?: Record<string, string>;
    badges?: Badge[];
    scorePercent?: number;
    pages?: number[];
  } = $props();

  function formatAddedDate(value: string) {
    return new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' }).format(new Date(value));
  }
  function authorNames() {
    return document?.authors?.map((author) => `${author.first_name} ${author.last_name}`.trim()).filter(Boolean) ?? [];
  }
</script>

<a class="document-card document-card-link" href={href}>
  <div class="document-visual">
    {#if thumbnailUrl}<img class="document-thumbnail" src={thumbnailUrl} alt="" />{:else}<span class="paper-lines" aria-hidden="true"></span>{/if}
    {#if document}<span class:ready={['Ready', 'Transcribed'].includes(documentStatusLabel(document))} class:failed={documentStatusLabel(document) === 'Needs attention'} class="status">{documentStatusLabel(document)}</span>{/if}
  </div>
  <div class="document-copy">
    {#if document?.document_type}<p class="document-type">{document.document_type}</p>{/if}
    <h2>{title}</h2>
    <div class="document-authors">
      <strong>Authors</strong>
      <div class="author-summary">
        <span class="author-avatars">{#each (document?.authors ?? []).slice(0, 3) as author}<span class="mini-person-avatar">{#if authorPortraitUrls[author.id]}<img src={authorPortraitUrls[author.id]} alt="" />{:else}{author.first_name[0] ?? '?'}{author.last_name[0] ?? ''}{/if}</span>{/each}</span>
        <span class="author-names" title={authorNames().join(', ')}>{document ? (authorNames().join(', ') || 'No authors assigned') : 'Author details unavailable'}</span>
      </div>
    </div>
    <small class="document-date">
      {#if document?.date}{formatDocumentDate(document.date, document.date_precision)}{:else if document}Date not specified{:else}Date unavailable{/if}
      {#if document?.created_at} · Added {formatAddedDate(document.created_at)}{/if}
    </small>
    {#if badges.length || scorePercent !== undefined || pages.length}
      <div class="document-result-meta">
        {#if scorePercent !== undefined}<span class="evidence-score" title="Share of available weighted evidence points; not a probability">{scorePercent}% score</span>{/if}
        {#if badges.length}<ul class="facets" aria-label="Criterion evidence">{#each badges as badge}<li class:positive={badge.state === 'matched'} class:negative={badge.state === 'not_matched'} class:uncertain={badge.state === 'unknown'} aria-label={`${badge.label}: ${badge.state === 'matched' ? 'matched' : badge.state === 'not_matched' ? 'verified nonmatch' : 'unknown'}`}><span aria-hidden="true">{badge.state === 'matched' ? '✓' : badge.state === 'not_matched' ? '✕' : '?'}</span></li>{/each}</ul>{/if}
        {#if pages.length}<span class="result-pages">{pages.length === 1 ? 'Page' : 'Pages'} {pages.join(', ')}</span>{/if}
      </div>
    {/if}
  </div>
</a>

<style>
  .document-result-meta { display: flex; flex-wrap: wrap; align-items: center; gap: .35rem .55rem; margin-top: .3rem; }
  .evidence-score { color: var(--forest); font-size: .82rem; font-weight: 800; white-space: nowrap; }
  .facets { display: flex; flex-wrap: wrap; gap: .25rem; margin: 0; padding: 0; list-style: none; }
  .facets li { display: inline-flex; align-items: center; justify-content: center; min-width: 1.35rem; height: 1.35rem; padding: .08rem; border-radius: 99px; font-size: .78rem; font-weight: 800; }
  .positive { color: #165c38; background: #e3f4e9; }
  .negative { color: #a53232; background: #fceae8; }
  .uncertain { color: #614c21; background: #fff4d8; }
  .result-pages { color: var(--muted); font-size: .72rem; }
</style>
