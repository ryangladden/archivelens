<script lang="ts">
  import type { AdminJob, JobStatistic } from '#lib/api.ts';

  type DisplayState = 'queued' | 'running' | 'succeeded' | 'failed';
  let { jobs, statistics, retrying, onRetryOne, onRetryAll, onRefresh } = $props<{
    jobs: AdminJob[];
    statistics: JobStatistic[];
    retrying: string;
    onRetryOne: (job: AdminJob) => Promise<void>;
    onRetryAll: () => Promise<void>;
    onRefresh: () => Promise<void>;
  }>();
  let openState = $state<DisplayState | null>(null);
  const states: { value: DisplayState; label: string }[] = [
    { value: 'queued', label: 'Queued' },
    { value: 'running', label: 'Running' },
    { value: 'succeeded', label: 'Succeeded' },
    { value: 'failed', label: 'Failed' }
  ];

  function displayState(state: string): DisplayState {
    if (state === 'queued' || state === 'dispatching') return 'queued';
    if (state === 'accepted' || state === 'running') return 'running';
    if (state === 'succeeded') return 'succeeded';
    return 'failed';
  }
  function count(state: DisplayState) {
    return statistics.reduce((total: number, item: JobStatistic) => total + (displayState(item.state) === state ? item.count : 0), 0);
  }
  function items(state: DisplayState) { return jobs.filter((job: AdminJob) => displayState(job.state) === state); }
  function toggle(state: DisplayState) { openState = openState === state ? null : state; }
  function jobType(value: AdminJob['job_type']) { return value === 'artifacts' ? 'Artifacts' : value[0].toUpperCase() + value.slice(1); }
</script>

<section class="admin-jobs" aria-labelledby="jobs-heading">
  <div class="jobs-heading">
    <div><p class="eyebrow">Processing</p><h2 id="jobs-heading">Jobs</h2></div>
    <button class="text-button" type="button" onclick={onRefresh}>Refresh statistics</button>
  </div>
  <div class="job-state-grid">
    {#each states as state}
      <button class:active={openState === state.value} class={`job-state-card ${state.value}`} type="button" aria-expanded={openState === state.value} aria-controls={`jobs-${state.value}`} onclick={() => toggle(state.value)}>
        <strong>{count(state.value)}</strong><span>{state.label}</span><small>{openState === state.value ? 'Hide jobs' : 'Show jobs'}</small>
      </button>
    {/each}
  </div>
  {#if openState}
    <section class="job-state-results" id={`jobs-${openState}`} aria-live="polite">
      <div class="job-results-heading">
        <h3>{states.find((state) => state.value === openState)?.label} jobs</h3>
        {#if openState === 'failed'}
          <button class:loading={retrying === 'all'} class="button quiet" type="button" disabled={retrying !== '' || !items(openState).some((job: AdminJob) => job.retryable)} onclick={onRetryAll}>{retrying === 'all' ? 'Retrying…' : 'Retry all failed'}</button>
        {/if}
      </div>
      {#if items(openState).length}
        <div class="job-list">
          {#each items(openState) as job}
            <article class="job-row">
              <div><strong>{job.document_title}</strong><small>{jobType(job.job_type)} · Attempt {job.attempt_number} · Updated {new Date(job.updated_at).toLocaleString()}</small><small>Job ID {job.id} · Attempt ID {job.attempt_id}</small>{#if job.error_message}<span>{job.error_message}</span>{/if}</div>
              {#if openState === 'failed'}<button class:loading={retrying === job.id} class="button quiet" type="button" disabled={!job.retryable || retrying !== ''} onclick={() => onRetryOne(job)}>{retrying === job.id ? 'Retrying…' : 'Retry'}</button>{/if}
            </article>
          {/each}
        </div>
      {:else}
        <p class="muted">No {openState} jobs.</p>
      {/if}
    </section>
  {/if}
</section>
