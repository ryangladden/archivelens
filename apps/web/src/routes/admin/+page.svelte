<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import AdminJobsPanel from '#lib/AdminJobsPanel.svelte';
  import SectionHeading from '#lib/SectionHeading.svelte';
  import { createUser, currentUser, deleteUser, formatApiError, getAdminJobs, listUsers, retryAdminJob, retryAdminJobs, type AdminJob, type JobStatistic, type User } from '#lib/api.ts';

  let user = $state<User | null>(null);
  let users = $state<User[]>([]);
  let loading = $state(true);
  let error = $state('');
  let creating = $state(false);
  let firstName = $state(''); let lastName = $state(''); let email = $state(''); let temporaryPassword = $state('');
  let jobs = $state<AdminJob[]>([]); let statistics = $state<JobStatistic[]>([]); let retrying = $state('');
  let sessionLoading = $state(true);
  let sessionError = $state('');

  onMount(() => { void loadAdmin(); });
  async function loadAdmin() {
    sessionLoading = true;
    sessionError = '';
    try {
      const sessionUser = await currentUser();
      if (!sessionUser) { await goto('/'); return; }
      if (sessionUser.role !== 'admin') { await goto('/documents'); return; }
      user = sessionUser;
      await refresh();
    } catch (reason) {
      sessionError = formatApiError(reason, 'Admin settings could not be opened.');
    } finally { sessionLoading = false; }
  }
  async function refresh() { loading = true; error = ''; try { const [userResult, jobResult] = await Promise.all([listUsers(), getAdminJobs()]); users = userResult.items; jobs = jobResult.jobs; statistics = jobResult.statistics; } catch (reason) { error = formatApiError(reason, 'Admin data could not be loaded.'); } finally { loading = false; } }
  async function submit() {
    creating = true; error = '';
    try { await createUser({ email, first_name: firstName, last_name: lastName, temporary_password: temporaryPassword }); firstName=''; lastName=''; email=''; temporaryPassword=''; await refresh(); }
    catch (reason) { error = formatApiError(reason, 'The account could not be created.'); }
    finally { creating = false; }
  }
  async function remove(account: User) {
    if (!confirm(`Delete the account for ${account.first_name} ${account.last_name}?`)) return;
    error = '';
    try { await deleteUser(account.id); await refresh(); } catch (reason) { error = formatApiError(reason, 'The account could not be deleted.'); }
  }
  async function retryOne(job: AdminJob) { retrying=job.id;error='';try{await retryAdminJob(job.id);await refresh();}catch(reason){error=formatApiError(reason,'The job could not be retried.');}finally{retrying='';} }
  async function retryAll() { retrying='all';error='';try{await retryAdminJobs('all');await refresh();}catch(reason){error=formatApiError(reason,'The jobs could not be retried.');}finally{retrying='';} }
</script>

<svelte:head><title>Admin settings · Archive Lens</title></svelte:head>
{#if user}<AppShell {user} active="admin">
  <main class="settings-page"><header class="settings-heading"><p class="eyebrow">Administration</p><h1>Admin settings</h1><p class="muted">Create and remove Archive Lens accounts.</p></header>
    {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
    <div class="admin-layout"><section class="settings-card"><h2>Create account</h2><p class="muted">The user must replace this temporary password when they first sign in.</p><form onsubmit={(event) => { event.preventDefault(); submit(); }}>
      <div class="field-row"><label>First name<input bind:value={firstName} autocomplete="off" required /></label><label>Last name<input bind:value={lastName} autocomplete="off" required /></label></div>
      <label>Email address<input type="email" bind:value={email} autocomplete="off" required /></label>
      <label>Temporary password<input type="password" bind:value={temporaryPassword} autocomplete="new-password" minlength="12" maxlength="72" required /><span class="field-note">Use 12–72 characters.</span></label>
      <div class="form-actions"><button class="button primary" type="submit" disabled={creating}>{creating ? 'Creating…' : 'Create account'}</button></div>
    </form></section>
    <section class="settings-card user-management"><SectionHeading eyebrow="Account management" title="Users" count={users.length}><button class="text-button" type="button" onclick={refresh}>Refresh</button></SectionHeading>
      {#if loading}<p class="muted">Loading accounts…</p>{:else}<div class="user-list">{#each users as account}<article class="user-row"><span class="avatar">{account.first_name[0]}{account.last_name[0]}</span><div><strong>{account.first_name} {account.last_name}</strong><small>{account.email}</small><span class="user-badges"><span>{account.role}</span>{#if account.password_reset_required}<span>Reset required</span>{/if}</span></div><button class="button danger" type="button" disabled={account.id === user.id} title={account.id === user.id ? 'You cannot delete your own account' : 'Delete account'} onclick={() => remove(account)}>Delete</button></article>{/each}</div>{/if}
    </section></div>
    <AdminJobsPanel {jobs} {statistics} {retrying} onRetryOne={retryOne} onRetryAll={retryAll} onRefresh={refresh} />
  </main>
</AppShell>{/if}
{#if !user}
  <main class="settings-page">
    {#if sessionLoading}<p class="muted">Loading admin settings…</p>{:else if sessionError}
      <p class="form-message error" role="alert">{sessionError}</p>
      <button class="button primary" type="button" onclick={loadAdmin}>Try again</button>
    {/if}
  </main>
{/if}
