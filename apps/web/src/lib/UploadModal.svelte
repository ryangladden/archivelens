<script lang="ts">
  import { onDestroy } from 'svelte';
  import PersonModal from '#lib/PersonModal.svelte';
  import PersonMultiSelect from '#lib/PersonMultiSelect.svelte';
  import CalendarDateInput from '#lib/CalendarDateInput.svelte';
  import { associatePersonDocument, createDocument, uploadDocument, formatApiError, type Document, type Person } from '#lib/api.ts';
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

  const acceptedExtensions = new Set(['jpg','jpeg','png','webp','tif','tiff','bmp','heic','heif','pdf','txt','md','markdown','rtf','doc','docx','odt','fodt']);
  const mimeByExtension: Record<string,string> = {
    jpg:'image/jpeg',jpeg:'image/jpeg',png:'image/png',webp:'image/webp',tif:'image/tiff',tiff:'image/tiff',bmp:'image/bmp',heic:'image/heic',heif:'image/heif',pdf:'application/pdf',
    txt:'text/plain',md:'text/markdown',markdown:'text/markdown',rtf:'application/rtf',doc:'application/msword',docx:'application/vnd.openxmlformats-officedocument.wordprocessingml.document',odt:'application/vnd.oasis.opendocument.text',fodt:'application/vnd.oasis.opendocument.text-flat-xml'
  };
  const natural = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

  function relativeName(file: File) { return (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name; }
  function fileMIME(file: File) { return mimeByExtension[file.name.split('.').pop()?.toLowerCase() ?? ''] || file.type || ''; }
  function selectFiles(list: FileList | null, fromDirectory = false) {
    const incoming = Array.from(list ?? []).filter((file) => acceptedExtensions.has(file.name.split('.').pop()?.toLowerCase() ?? ''));
    if (fromDirectory) incoming.sort((a,b) => natural.compare(relativeName(a), relativeName(b)));
    const standalone = incoming.filter((file) => !fileMIME(file).startsWith('image/'));
    uploadError = '';
    if (!incoming.length) { selectedFiles=[]; uploadError='No supported document or image files were found.'; updatePreview(); return; }
    if (incoming.length > 100) { selectedFiles=[]; uploadError='A document can contain at most 100 selected files.'; updatePreview(); return; }
    if (standalone.length > 1 || (standalone.length === 1 && incoming.length > 1)) { selectedFiles=[]; uploadError='Upload one PDF or typed document by itself, or up to 100 image files.'; updatePreview(); return; }
    if (incoming.reduce((total,file)=>total+file.size,0) > 250 * 1024 * 1024) { selectedFiles=[]; uploadError='The selected files exceed the 250 MB total limit.'; updatePreview(); return; }
    if (incoming.some((file) => ['txt', 'md', 'markdown', 'rtf'].includes(file.name.split('.').pop()?.toLowerCase() ?? '') && file.size > 16 * 1024 * 1024)) { selectedFiles=[]; uploadError='Text, Markdown, and RTF documents must be 16 MB or smaller.'; updatePreview(); return; }
    selectedFiles = incoming;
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
    const file = selectedFiles[0];
    if (!file) { uploadError = 'Choose a document, one or more images, or a folder.'; return; }
    uploadBusy = true; uploadError = '';
    try {
      uploadStep = 'Creating document record…';
      const sources = selectedFiles.map((source) => ({ filename: relativeName(source), declared_mime_type: fileMIME(source) }));
      const document = await createDocument({ title, document_type: documentType, medium: 'visual', date: documentDate || undefined, location: location.trim() || undefined, original_filename: sources[0].filename, declared_mime_type: sources[0].declared_mime_type, sources });
      if (authors.length || mentions.length) {
        uploadStep = 'Connecting Persons…';
        await Promise.all([
          ...authors.map((person) => associatePersonDocument(person.id, document.id, 'author')),
          ...mentions.map((person) => associatePersonDocument(person.id, document.id, 'mention'))
        ]);
      }
      uploadStep = `Uploading ${selectedFiles.length === 1 ? 'source' : `${selectedFiles.length} pages`}…`;
      await uploadDocument(document, selectedFiles);
      onsuccess(`${document.title} was uploaded and queued for processing.`, document);
    } catch (error) {
      uploadError = formatApiError(error, 'The upload could not be completed.');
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
