<script lang="ts">
  let { firstName, lastName, src = '', alt = '', size = 'medium' }: {
    firstName: string;
    lastName: string;
    src?: string;
    alt?: string;
    size?: 'small' | 'medium' | 'large';
  } = $props();

  const initials = $derived(`${firstName[0] ?? ''}${lastName[0] ?? ''}`);
</script>

{#if src}
  <img class="person-avatar" class:small={size === 'small'} class:large={size === 'large'} src={src} {alt} />
{:else}
  <span class="person-avatar initials" class:small={size === 'small'} class:large={size === 'large'} aria-hidden={alt ? undefined : 'true'} role={alt ? 'img' : undefined} aria-label={alt || undefined}>{initials}</span>
{/if}

<style>
  .person-avatar {
    width: 2.5rem;
    height: 2.5rem;
    flex: 0 0 auto;
    display: block;
    overflow: hidden;
    border-radius: 50%;
    background: color-mix(in srgb, var(--forest-light) 12%, var(--paper));
    color: var(--forest-light);
    object-fit: cover;
  }

  .person-avatar.initials {
    display: grid;
    place-items: center;
    font-family: Georgia, serif;
    font-weight: 700;
  }

  .person-avatar.small { width: 1.65rem; height: 1.65rem; font-size: .55rem; }
  .person-avatar.large { width: 10rem; height: 10rem; font-size: 3rem; }

  @media (max-width: 800px) {
    .person-avatar.large { width: 8rem; height: 8rem; }
  }
</style>
