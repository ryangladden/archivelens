<!-- Retained as the previous cropper implementation while the easy-crop experiment is evaluated. -->
<script lang="ts">
  import { Cropper } from '@we-are-singular/svelte-chop-chop';
  import '@we-are-singular/svelte-chop-chop/themes/minimal';
  let { source }: { source: File } = $props();
</script>
<div class="portrait-cropper legacy-cropper" hidden><Cropper src={source} aspectRatio={1} initialCropScale={.78} grid="rule-of-thirds" /></div>
