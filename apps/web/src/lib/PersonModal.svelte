<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonCropperEasy from '#lib/PersonCropperEasy.svelte';
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import { cancelPersonPortrait, createPerson, formatApiError, uploadPersonPortrait, type Person } from '#lib/api.ts';
  import { portraitRetryError } from './person-modal.ts';
  let { onclose, onsuccess }: { onclose: () => void; onsuccess: (message: string, person: Person) => void } = $props();
  let busy = $state(false);
  let step = $state('');
  let error = $state('');
  let firstName = $state('');
  let lastName = $state('');
  let dateOfBirth = $state('');
  let dateOfDeath = $state('');
  let gender = $state<Person['gender']>('unspecified');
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
    if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type)) { error = 'Choose a PNG, JPEG, or WebP photo.'; return; }
    if (file.size > 25 * 1024 * 1024) { error = 'Choose a photo smaller than 25 MB.'; return; }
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
      const person = await cancelPersonPortrait(createdPerson.id);
      const name = `${person.first_name} ${person.last_name}`.trim();
      onsuccess(person.portrait_state === 'available'
        ? `${name} was added to Persons with a portrait.`
        : `${name} was added to Persons without a portrait.`, person);
    } catch (reason) {
      error = formatApiError(reason, 'The portrait could not be cleared. Try again.');
    } finally { busy = false; step = ''; }
  }

  async function submit() {
    const file = croppedPortrait;
    if (!createdPerson && dateOfBirth && dateOfDeath && dateOfDeath < dateOfBirth) { error = 'Date of death cannot be earlier than date of birth.'; return; }
    const retryError = portraitRetryError(createdPerson, file);
    if (retryError) { error = retryError; return; }
    if (selectedFiles?.length && !cropSource) { error = 'Choose a PNG, JPEG, or WebP photo.'; return; }
    if (cropSource && (!file || !portraitThumbnail)) { error = 'Finish cropping the photo before adding this Person.'; return; }
    busy = true; error = '';
    try {
      let person = createdPerson;
      if (!person) {
        step = 'Creating Person…';
        person = await createPerson({ first_name: firstName, last_name: lastName, date_of_birth: dateOfBirth || undefined, date_of_death: dateOfDeath || undefined, gender, portrait_filename: file ? 'portrait.webp' : undefined, portrait_mime_type: file ? 'image/webp' : undefined });
        createdPerson = person;
      }
      if (file && portraitThumbnail) {
        step = 'Uploading portrait…';
        await uploadPersonPortrait(person, file, portraitThumbnail);
      }
      onsuccess(`${person.first_name} ${person.last_name}`.trim() + ' was added to Persons.', person);
    } catch (reason) {
      error = createdPerson
        ? `Person was added, but the portrait upload was not confirmed. Try again or keep the Person without a portrait. ${formatApiError(reason, 'The portrait could not be uploaded.')}`
        : formatApiError(reason, 'The Person could not be created.');
    } finally { busy = false; step = ''; }
  }
</script>

<div class="modal-backdrop" role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !busy) close(); }}>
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
      {#if error}<p class="form-message error" role="alert">{error}</p>{/if}{#if step}<p class="form-message working"><span class="spinner"></span>{step}</p>{/if}
      <div class="form-actions"><button class="button quiet" type="button" onclick={close} disabled={busy}>{createdPerson ? 'Keep Person' : 'Cancel'}</button><button class="button primary" type="submit" disabled={busy}>{busy ? 'Adding…' : createdPerson ? 'Retry portrait' : 'Add Person'}</button></div>
    </form>
  </div>
</div>
