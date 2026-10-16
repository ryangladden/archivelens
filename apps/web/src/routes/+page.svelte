<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { ApiError, currentUser, login, register, registrationAvailable, type User } from '#lib/api.ts';

  type AuthMode = 'register' | 'login';
  let checking = true;
  let authMode: AuthMode = 'login';
  let canRegister = false;
  let user: User | null = null;
  let authBusy = false;
  let authError = '';
  let email = '';
  let password = '';
  let firstName = '';
  let lastName = '';

  onMount(async () => {
    try {
      const [sessionUser, available] = await Promise.all([currentUser(), registrationAvailable()]);
      user = sessionUser;
      canRegister = available;
      if (user) await goto(user.password_reset_required ? '/account' : '/documents');
      else authMode = available ? 'register' : 'login';
    } catch {
      authError = 'The archive service is unavailable. Try again in a moment.';
    } finally {
      checking = false;
    }
  });

  async function submitAuth() {
    authBusy = true;
    authError = '';
    try {
      user = authMode === 'register'
        ? await register({ email, first_name: firstName, last_name: lastName, password })
        : await login(email, password);
      await goto(user.password_reset_required ? '/account' : '/documents');
    } catch (error) {
      authError = error instanceof ApiError ? error.message : 'Unable to reach Archive Lens.';
      if (error instanceof ApiError && error.code === 'registration_closed') {
        canRegister = false;
        authMode = 'login';
      }
    } finally {
      authBusy = false;
    }
  }
</script>

<svelte:head><title>Archive Lens</title><meta name="description" content="Preserve, understand, and share the stories in your archive." /></svelte:head>

{#if checking}
  <main class="center-screen"><div class="brand-mark" aria-hidden="true"><span></span></div><p class="eyebrow">Opening your archive</p><div class="loading-line"><span></span></div></main>
{:else}
  <main class="auth-shell">
    <section class="auth-story">
      <div class="wordmark"><div class="brand-mark small" aria-hidden="true"><span></span></div><strong>Archive Lens</strong></div>
      <div class="story-copy"><p class="eyebrow">A home for living history</p><h1>Every document<br />holds a doorway.</h1><p>Preserve the photographs, letters, and recordings that carry your history—and make them easier to understand together.</p></div>
      <p class="story-note">Private by default · Built for long-term memory</p>
    </section>
    <section class="auth-panel">
      <div class="auth-card">
        <p class="eyebrow">{authMode === 'register' ? 'Begin your archive' : 'Welcome back'}</p>
        <h2>{authMode === 'register' ? 'Create the first account' : 'Sign in to Archive Lens'}</h2>
        <p class="muted">{authMode === 'register' ? 'This first account becomes the local archive owner. Registration closes after it is created.' : 'Use your local account to continue.'}</p>
        <form onsubmit={(event) => { event.preventDefault(); submitAuth(); }}>
          {#if authMode === 'register'}<div class="field-row"><label>First name<input bind:value={firstName} autocomplete="given-name" required /></label><label>Last name<input bind:value={lastName} autocomplete="family-name" required /></label></div>{/if}
          <label>Email address<input type="email" bind:value={email} autocomplete="email" placeholder="you@example.com" required /></label>
          <label>Password<input type="password" bind:value={password} autocomplete={authMode === 'register' ? 'new-password' : 'current-password'} minlength={authMode === 'register' ? 12 : undefined} maxlength="72" required />{#if authMode === 'register'}<span class="field-note">Use 12–72 characters.</span>{/if}</label>
          {#if authError}<p class="form-message error" role="alert">{authError}</p>{/if}
          <button class="button primary wide" type="submit" disabled={authBusy}>{authBusy ? 'One moment…' : authMode === 'register' ? 'Create archive account' : 'Sign in'}</button>
        </form>
        {#if canRegister}<button class="text-button" type="button" onclick={() => { authMode = authMode === 'register' ? 'login' : 'register'; authError = ''; }}>{authMode === 'register' ? 'Already created an account? Sign in' : 'Need to create the first account?'}</button>{/if}
      </div>
    </section>
  </main>
{/if}
