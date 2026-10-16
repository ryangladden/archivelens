<script lang="ts">
  import { onMount } from 'svelte';
  import Cropper, { type CropArea, type OnCropCompleteEvent } from 'svelte-easy-crop';

  let { source, oncancel, oncomplete }: { source: File; oncancel: () => void; oncomplete: (portrait: File, thumbnail: File) => void } = $props();
  let sourceURL = $state('');
  let crop = $state({ x: 0, y: 0 });
  let zoom = $state(1);
  let cropPixels = $state<CropArea | null>(null);
  let busy = $state(false);
  let error = $state('');

  onMount(() => {
    sourceURL = URL.createObjectURL(source);
    return () => URL.revokeObjectURL(sourceURL);
  });

  function cropComplete(event: OnCropCompleteEvent) { cropPixels = event.pixels; }
  function loadImage(url: string) {
    return new Promise<HTMLImageElement>((resolve, reject) => {
      const image = new Image(); image.onload = () => resolve(image); image.onerror = () => reject(new Error('The selected photo could not be read.')); image.src = url;
    });
  }
  function canvasBlob(canvas: HTMLCanvasElement, quality: number) {
    return new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => blob ? resolve(blob) : reject(new Error('WebP export is unavailable.')), 'image/webp', quality));
  }
  async function confirm() {
    if (!cropPixels) { error = 'Move or zoom the photo before confirming the crop.'; return; }
    busy = true; error = '';
    try {
      const image = await loadImage(sourceURL);
      const portraitCanvas = document.createElement('canvas'); portraitCanvas.width = 512; portraitCanvas.height = 512;
      const portraitContext = portraitCanvas.getContext('2d');
      if (!portraitContext) throw new Error('The crop could not be rendered.');
      portraitContext.drawImage(image, cropPixels.x, cropPixels.y, cropPixels.width, cropPixels.height, 0, 0, 512, 512);
      const portraitBlob = await canvasBlob(portraitCanvas, .86);
      const thumbnailCanvas = document.createElement('canvas'); thumbnailCanvas.width = 48; thumbnailCanvas.height = 48;
      const thumbnailContext = thumbnailCanvas.getContext('2d');
      if (!thumbnailContext) throw new Error('The thumbnail could not be rendered.');
      thumbnailContext.drawImage(portraitCanvas, 0, 0, 48, 48);
      const thumbnailBlob = await canvasBlob(thumbnailCanvas, .82);
      oncomplete(new File([portraitBlob], 'portrait.webp', { type: 'image/webp' }), new File([thumbnailBlob], 'thumbnail.webp', { type: 'image/webp' }));
    } catch (reason) { error = reason instanceof Error ? reason.message : 'The crop could not be created.'; }
    finally { busy = false; }
  }
</script>

<div class="portrait-crop-step">
  <div class="portrait-cropper easy-cropper">{#if sourceURL}<Cropper image={sourceURL} bind:crop bind:zoom aspect={1} cropShape="round" showGrid={true} oncropcomplete={cropComplete} />{/if}</div>
  <label class="crop-zoom">Zoom<input type="range" min="1" max="3" step="0.01" bind:value={zoom} /></label>
  {#if error}<p class="form-message error" role="alert">{error}</p>{/if}
  <div class="crop-footer"><button class="text-button" type="button" onclick={oncancel}>Choose a different photo</button><button class="button primary" type="button" disabled={busy} onclick={confirm}>{busy ? 'Preparing…' : 'Use this crop'}</button></div>
</div>
