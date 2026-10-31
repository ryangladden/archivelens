<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonCropperEasy from '#lib/PersonCropperEasy.svelte';
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import { type Person } from '#lib/api.ts';
  import { relationshipOptionsForGender } from './person-relationship-options.ts';
  import { keepPersonWithoutPortrait, portraitFileError, submitPersonCreation } from './person-creation-presenter.ts';
  let { onclose, onsuccess, initialFirstName = '', initialLastName = '' }: { onclose: () => void; onsuccess: (message: string, person: Person) => void; initialFirstName?: string; initialLastName?: string } = $props();
  let busy = $state(false);
  let step = $state('');
  let error = $state('');
  let firstName = $state('');
  let lastName = $state('');
  $effect(() => { firstName = initialFirstName; lastName = initialLastName; });
  let dateOfBirth = $state('');
  let dateOfDeath = $state('');
  let gender = $state<Person['gender']>('unspecified');
  let relationshipToYou = $state('');
  const relationshipOptions = $derived(relationshipOptionsForGender(gender));
  $effect(() => { if (!relationshipOptions.some(([, options]) => options.some(([value]) => value === relationshipToYou))) relationshipToYou = ''; });
  let selectedFiles = $state<FileList | undefined>(undefined);
  let cropSource = $state<File | undefined>(undefined);
  let croppedPortrait = $state<File | undefined>(undefined);
  let portraitThumbnail = $state<File | undefined>(undefined);
  let portraitPreview = $state('');
  let createdPerson = $state<Person | null>(null);

  onDestroy(() => {
    if (portraitPreview) URL.revokeObjectURL(portraitPreview);
  });

  function fileChanged() {
    error = '';
    const file = selectedFiles?.[0];
    cropSource = undefined;
    croppedPortrait = undefined;
    portraitThumbnail = undefined;
    if (portraitPreview) { URL.revokeObjectURL(portraitPreview); portraitPreview = ''; }
    if (!file) return;
    const invalid = portraitFileError(file);
    if (invalid) { error = invalid; return; }
    cropSource = file;
  }

  function cropComplete(portrait: File, thumbnail: File) {
    croppedPortrait = portrait; portraitThumbnail = thumbnail;
    if (portraitPreview) URL.revokeObjectURL(portraitPreview);
    portraitPreview = URL.createObjectURL(portrait);
  }

  async function close() {
    if (!createdPerson) { onclose(); return; }
    busy = true;
    error = '';
    step = 'Keeping Person…';
    try {
      const result = await keepPersonWithoutPortrait(createdPerson.id);
      if (result.status === 'kept') onsuccess(result.message, result.person);
      else error = result.message;
    } finally { busy = false; step = ''; }
  }

  async function submit() {
    busy = true; error = '';
    try {
      const result = await submitPersonCreation({
        createdPerson, firstName, lastName, dateOfBirth, dateOfDeath, gender, relationshipToYou,
        selectedFileCount: selectedFiles?.length ?? 0, cropSource,
        portrait: croppedPortrait, thumbnail: portraitThumbnail
      }, (nextStep) => step = nextStep);
      if (result.status === 'created') { createdPerson = result.person; onsuccess(result.message, result.person); }
      else { createdPerson = result.createdPerson; error = result.message; }
    } finally { busy = false; step = ''; }
  }
</script>

<div class="modal-backdrop" data-viewer-popup role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !busy) close(); }}>
  <div class="upload-modal person-modal" role="dialog" aria-modal="true" aria-labelledby="person-modal-title">
    <div class="modal-header"><div><p class="eyebrow">New Person</p><h2 id="person-modal-title">Add a Person to your archive</h2></div><button class="icon-button" type="button" aria-label="Close Person dialog" onclick={close} disabled={busy}>×</button></div>
    <p class="muted modal-intro">Add their details and optionally choose a photo.</p>
    <form class="upload-form" onsubmit={(event) => { event.preventDefault(); submit(); }}>
      {#if !cropSource}
        <label class="person-photo-drop"><input type="file" accept="image/png,image/jpeg,image/webp,.png,.jpg,.jpeg,.webp" bind:files={selectedFiles} onchange={fileChanged} /><span>＋</span><strong>Choose photo <span class="optional">Optional</span></strong><small>PNG, JPEG, or WebP · 25 MB maximum</small></label>
      {:else if !croppedPortrait}
        <PersonCropperEasy source={cropSource} oncancel={() => { cropSource=undefined; selectedFiles=undefined; }} oncomplete={cropComplete} />
      {:else}
        <div class="portrait-confirmed"><img src={portraitPreview} alt="Cropped portrait preview" /><div><strong>Portrait ready</strong><small>512 × 512 WebP</small><button class="text-button" type="button" onclick={() => { croppedPortrait=undefined; if (portraitPreview) { URL.revokeObjectURL(portraitPreview); portraitPreview=''; } }}>Adjust crop</button></div></div>
      {/if}
      <div class="field-row"><label><span class="field-label">First name</span><input bind:value={firstName} autocomplete="off" required disabled={!!createdPerson} /></label><label><span class="field-label">Last name <span class="optional">Optional</span></span><input bind:value={lastName} autocomplete="off" disabled={!!createdPerson} /></label></div>
      <div class="field-row"><div class="calendar-form-field"><span class="field-label">Date of birth <span class="optional">Optional</span></span><CalendarDateInput id="person-date-birth" label="Date of birth" bind:value={dateOfBirth} disabled={!!createdPerson} /></div><div class="calendar-form-field"><span class="field-label">Date of death <span class="optional">Optional</span></span><CalendarDateInput id="person-date-death" label="Date of death" bind:value={dateOfDeath} disabled={!!createdPerson} /></div></div>
      <label><span class="field-label">Gender <span class="optional">Optional</span></span><select bind:value={gender} disabled={!!createdPerson}><option value="unspecified">Not specified</option><option value="female">Female</option><option value="male">Male</option><option value="other">Other</option></select></label>
      <label><span class="field-label">Relationship to you <span class="optional">Optional</span></span><select bind:value={relationshipToYou} disabled={!!createdPerson}><option value="">Not specified</option>{#each relationshipOptions as [group, options]}<optgroup label={group}>{#each options as [value, label]}<option value={value}>{label}</option>{/each}</optgroup>{/each}</select></label>
      {#if error}<p class="form-message error" role="alert">{error}</p>{/if}{#if step}<p class="form-message working"><span class="spinner"></span>{step}</p>{/if}
      <div class="form-actions"><button class="button quiet" type="button" onclick={close} disabled={busy}>{createdPerson ? 'Keep Person' : 'Cancel'}</button><button class="button primary" type="submit" disabled={busy}>{busy ? 'Adding…' : createdPerson ? 'Retry portrait' : 'Add Person'}</button></div>
    </form>
  </div>
</div>
