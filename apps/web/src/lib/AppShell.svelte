<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { getDiscoveryQueryOptions, formatApiError, logout, type User } from '#lib/api.ts';

  let { user, active = 'documents', allowPasswordReset = false, children }: { user: User; active?: 'documents' | 'persons' | 'collections' | 'discovery' | 'account' | 'admin'; allowPasswordReset?: boolean; children: import('svelte').Snippet } = $props();
  let discoveryEnabled = $state(false);
  let collapsed = $state(false);
  let dark = $state(false);
  let accountMenuOpen = $state(false);
  let signOutError = $state('');
  let signingOut = $state(false);

  onMount(() => {
    collapsed = localStorage.getItem('archivelens.sidebar') === 'collapsed';
    dark = localStorage.getItem('archivelens.theme') === 'dark';
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    if (user.password_reset_required && !allowPasswordReset) goto('/account');
    else void getDiscoveryQueryOptions().then(() => discoveryEnabled = true).catch(() => { discoveryEnabled = false; });
  });

  function toggleTheme() {
    dark = !dark;
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    localStorage.setItem('archivelens.theme', dark ? 'dark' : 'light');
  }

  function toggleSidebar() {
    collapsed = !collapsed;
    localStorage.setItem('archivelens.sidebar', collapsed ? 'collapsed' : 'open');
  }

  async function signOut() {
    if (signingOut) return;
    signingOut = true;
    signOutError = '';
    try {
      await logout();
      await goto('/');
    } catch (reason) {
      signOutError = formatApiError(reason, 'Sign out could not be completed. Please try again.');
    } finally {
      signingOut = false;
    }
  }
</script>

<div class:sidebar-collapsed={collapsed} class="app-shell">
  <aside class="app-sidebar" aria-label="Archive navigation">
    <div class="sidebar-brand"><div class="wordmark"><div class="brand-mark small" aria-hidden="true"><span></span></div>{#if !collapsed}<strong>Archive Lens</strong>{/if}</div></div>
    <nav class="side-nav">
      <a class:active={active === 'documents'} href="/documents"><span class="nav-icon"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 3h11a3 3 0 0 1 3 3v15H8a3 3 0 0 1-3-3V3Zm3 0v15a3 3 0 0 0-3 3m6-13h5m-5 4h5" /></svg></span>{#if !collapsed}<span>Documents</span>{/if}</a>
      <a class:active={active === 'persons'} href="/persons"><span class="nav-icon"><svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="8" r="4"/><path d="M4.5 21a7.5 7.5 0 0 1 15 0" /></svg></span>{#if !collapsed}<span>Persons</span>{/if}</a>
      {#if discoveryEnabled}<a class:active={active === 'discovery'} aria-current={active === 'discovery' ? 'page' : undefined} href="/discovery"><span class="nav-icon" aria-hidden="true">◇</span>{#if !collapsed}<span>Discovery <small>Search</small></span>{/if}</a>{/if}
      <a class:active={active === 'collections'} href="/collections" aria-disabled="true" onclick={(event) => event.preventDefault()}><span class="nav-icon"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 5h5v16H3zM10 3h5v18h-5zM17 6h4v15h-4zM2 21h20" /></svg></span>{#if !collapsed}<span>Collections</span><small>Soon</small>{/if}</a>
    </nav>
    <div class="sidebar-bottom">
      <button class="side-action" type="button" onclick={toggleTheme}><span class="nav-icon">{dark ? '☼' : '☾'}</span>{#if !collapsed}<span>{dark ? 'Light mode' : 'Dark mode'}</span>{/if}</button>
      <div class="account-menu-wrap">
        {#if accountMenuOpen}<div class="account-menu"><a href="/account">Account settings</a>{#if user.role === 'admin'}<a href="/admin">Admin settings</a>{/if}</div>{/if}
        <button class="sidebar-account" class:active={accountMenuOpen} type="button" aria-expanded={accountMenuOpen} onclick={() => accountMenuOpen = !accountMenuOpen}><span class="avatar">{user.first_name?.[0]}{user.last_name?.[0]}</span>{#if !collapsed}<div><strong>{user.first_name} {user.last_name}</strong><small>{user.email}</small></div><span class="account-chevron" aria-hidden="true">⌃</span>{/if}</button>
      </div>
      {#if !collapsed}<button class="side-action sign-out" type="button" disabled={signingOut} onclick={signOut}><span class="nav-icon">↪</span><span>{signingOut ? 'Signing out…' : 'Sign out'}</span></button>{/if}
    </div>
  </aside>
  <button class="sidebar-toggle" type="button" aria-label={collapsed ? 'Expand navigation' : 'Collapse navigation'} onclick={toggleSidebar}><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16" /></svg></button>
  <div class="app-content">{#if signOutError}<p class="form-message error" role="alert">{signOutError}</p>{/if}{@render children()}</div>
</div>
