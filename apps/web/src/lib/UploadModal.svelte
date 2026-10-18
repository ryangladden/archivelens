<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonModal from '#lib/PersonModal.svelte';
  import PersonMultiSelect from '#lib/PersonMultiSelect.svelte';
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import { type Document, type Person } from '#lib/api.ts';
  import { fileMIME, relativeName, selectUploadFiles, submitDocumentUpload } from '#lib/document-upload-presenter.ts';
  let { onclose, onsuccess }: { onclose: () => void; onsuccess: (message: string, document: Document) => void } = $props();
  let uploadBusy = $state(false);
  let uploadStep = $state('');
  let uploadError = $state('');
  let title = $state('');
  let documentType = $state('letter');
  let documentDate = $state('');
  let location = $state('');
  let selectedFiles = $state<File[]>([]);
  let authors = $state<Person[]>([]);
  let mentions = $state<Person[]>([]);
  let personModalOpen = $state(false);
  let quickCreateRole = $state<'author' | 'mention'>('author');
  let previewURL = $state('');

  onDestroy(() => { if (previewURL) URL.revokeObjectURL(previewURL); });

  function selectFiles(list: FileList | null, fromDirectory = false) {
    const result = selectUploadFiles(list, fromDirectory);
    selectedFiles = result.files;
    uploadError = result.error;
    updatePreview();
  }

  function updatePreview() {
    const file = selectedFiles[0];
    if (previewURL) { URL.revokeObjectURL(previewURL); previewURL = ''; }
    if (!file) return;
    previewURL = URL.createObjectURL(file);
    if (!title) title = file.name.replace(/\.[^.]+$/, '').replace(/[-_]+/g, ' ');
  }

  async function submitUpload() {
    uploadBusy = true; uploadError = '';
    try {
      const result = await submitDocumentUpload(
        { files: selectedFiles, title, documentType, date: documentDate, location, authors, mentions },
        (step) => uploadStep = step
      );
      if (result.status === 'uploaded') onsuccess(result.message, result.document);
      else uploadError = result.message;
    } finally { uploadBusy = false; uploadStep = ''; }
  }
</script>

<div class="modal-backdrop" role="presentation" onclick={(event) => { if (event.target === event.currentTarget && !uploadBusy) onclose(); }}>
  <div class="upload-modal" role="dialog" aria-modal="true" aria-labelledby="upload-title">
    <div class="modal-header"><div><p class="eyebrow">New document</p><h2 id="upload-title">Add something worth remembering</h2></div><button class="icon-button" type="button" aria-label="Close upload dialog" onclick={onclose} disabled={uploadBusy}>×</button></div>
    <p class="muted modal-intro">Upload one PDF or typed document, up to 100 images, or a folder of images (250 MB total; 16 MB for text, Markdown, and RTF). Folder pages are naturally sorted by filename.</p>
    <form class="upload-form" onsubmit={(event) => { event.preventDefault(); submitUpload(); }}>
      <div class="source-pickers">
        <label class="file-drop"><input type="file" multiple accept=".pdf,.png,.jpg,.jpeg,.webp,.tif,.tiff,.bmp,.heic,.heif,.txt,.md,.markdown,.rtf,.doc,.docx,.odt,.fodt" onchange={(event) => selectFiles(event.currentTarget.files)} required={selectedFiles.length===0} /><span class="file-icon" aria-hidden="true">↥</span><strong>{selectedFiles.length ? `${selectedFiles.length} file${selectedFiles.length===1?'':'s'} selected` : 'Choose files'}</strong><small>PDF, Word, OpenDocument, RTF, text, Markdown, or images</small></label>
        <label class="button quiet folder-picker">Choose a folder<input type="file" multiple webkitdirectory={true} onchange={(event) => selectFiles(event.currentTarget.files, true)} /></label>
      </div>
      {#if selectedFiles.length > 1}<ol class="selected-pages">{#each selectedFiles as file, index}<li><span>{index+1}</span>{relativeName(file)}</li>{/each}</ol>{/if}
      {#if previewURL}<div class="upload-preview">{#if fileMIME(selectedFiles[0]) === 'application/pdf'}<iframe src={previewURL} title="Preview of the selected PDF"></iframe>{:else if fileMIME(selectedFiles[0]).startsWith('image/')}<img src={previewURL} alt="Preview of the first selected page" />{:else}<div class="typed-document-preview"><span aria-hidden="true">▤</span><strong>{selectedFiles[0].name}</strong><small>A page preview will be generated after upload.</small></div>{/if}</div>{/if}
      <div class="field-row"><label>Title<input bind:value={title} placeholder="A letter from summer 1962" required /></label><label>Document type<select bind:value={documentType}><option value="letter">Letter or correspondence</option><option value="journal">Journal page</option></select></label></div>
      <div class="field-row"><div class="calendar-form-field"><span class="field-label">Date <span class="optional">Optional</span></span><CalendarDateInput id="upload-document-date" label="Document date" bind:value={documentDate} /></div><label><span class="field-label">Location <span class="optional">Optional</span></span><input bind:value={location} placeholder="Denver, Colorado" /></label></div>
      <div class="field-row person-role-row"><PersonMultiSelect label="Authors" bind:selected={authors} excluded={mentions} onquickcreate={() => { quickCreateRole='author'; personModalOpen=true; }} /><PersonMultiSelect label="Mentions" bind:selected={mentions} excluded={authors} onquickcreate={() => { quickCreateRole='mention'; personModalOpen=true; }} /></div>
      {#if uploadError}<p class="form-message error" role="alert">{uploadError}</p>{/if}{#if uploadStep}<p class="form-message working"><span class="spinner"></span>{uploadStep}</p>{/if}
      <div class="form-actions"><button class="button quiet" type="button" onclick={onclose} disabled={uploadBusy}>Cancel</button><button class="button primary" type="submit" disabled={uploadBusy}>{uploadBusy ? 'Uploading…' : 'Add to archive'}</button></div>
    </form>
  </div>
  {#if personModalOpen}<PersonModal onclose={() => personModalOpen=false} onsuccess={(_, person) => { personModalOpen=false; if (quickCreateRole === 'author') authors=[...authors,person]; else mentions=[...mentions,person]; }} />{/if}
</div>
