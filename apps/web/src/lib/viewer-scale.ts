export function previewStageWidth(zoom: number): string {
  return `${zoom * 100}%`;
}

export function scaledTranscriptionFontSize(textScale: number, previewZoom: number): string {
  return `${textScale * 1.125 * previewZoom}rem`;
}
