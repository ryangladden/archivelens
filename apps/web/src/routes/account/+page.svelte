<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import AppShell from '#lib/AppShell.svelte';
  import { changePassword, currentUser, formatApiError, type User } from '#lib/api.ts';

  let user: User | null = null;
  let currentPassword = '';
  let newPassword = '';
  let confirmPassword = '';
  let busy = false;
  let error = '';
  let success = '';
  let accountLoading = true;
  let accountError = '';

  onMount(() => { void loadAccount(); });

  async function loadAccount() {
    accountLoading = true;
    accountError = '';
    try {
      const loadedUser = await currentUser();
      if (!loadedUser) { await goto('/'); return; }
      user = loadedUser;
    } catch (reason) {
      accountError = formatApiError(reason, 'Your account could not be loaded.');
    } finally { accountLoading = false; }
  }

  async function submit() {
    error = ''; success = '';
    if (newPassword !== confirmPassword) { error = 'New passwords do not match.'; return; }
    busy = true;
    try {
      await changePassword(currentPassword, newPassword);
      currentPassword = ''; newPassword = ''; confirmPassword = '';
      success = 'Your password has been changed.';
      const refreshedUser = await currentUser();
      if (refreshedUser) user = refreshedUser;
      else await goto('/');
    } catch (reason) {
      error = success
        ? formatApiError(reason, 'Your password changed, but your account details could not be refreshed. Reload the page.')
        : formatApiError(reason, 'Your password could not be changed.');
    }
    finally { busy = false; }
  }
</script>

<svelte:head><title>Account settings · Archive Lens</title></svelte:head>
{#if user}<AppShell {user} active="account" allowPasswordReset>
  <main class="settings-page"><header class="settings-heading"><p class="eyebrow">Your account</p><h1>Account settings</h1><p class="muted">Signed in as {user.email}</p></header>
    {#if user.password_reset_required}<div class="notice-banner"><strong>Choose a new password to continue.</strong><span>Your administrator gave you a temporary password.</span></div>{/if}
    <section class="settings-card"><h2>Change password</h2><form onsubmit={(event) => { event.preventDefault(); submit(); }}>
      <label>Current password<input type="password" bind:value={currentPassword} autocomplete="current-password" required /></label>
      <div class="field-row"><label>New password<input type="password" bind:value={newPassword} autocomplete="new-password" minlength="12" maxlength="72" required /><span class="field-note">Use 12–72 characters.</span></label><label>Confirm new password<input type="password" bind:value={confirmPassword} autocomplete="new-password" minlength="12" maxlength="72" required /></label></div>
      {#if error}<p class="form-message error" role="alert">{error}</p>{/if}{#if success}<p class="success-banner" role="status">{success}</p>{/if}
      <div class="form-actions"><button class="button primary" type="submit" disabled={busy}>{busy ? 'Changing…' : 'Change password'}</button></div>
    </form></section>
  </main>
</AppShell>{/if}
{#if !user}
  <main class="settings-page">
    {#if accountLoading}<p class="muted">Loading account…</p>{:else if accountError}
      <p class="form-message error" role="alert">{accountError}</p>
      <button class="button primary" type="button" onclick={loadAccount}>Try again</button>
    {/if}
  </main>
{/if}
