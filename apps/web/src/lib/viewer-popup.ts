const popupAttribute = 'data-viewer-popup';

export function isOutsideViewerPopup(path: readonly EventTarget[]): boolean {
  return !path.some((target) =>
    'hasAttribute' in target &&
    typeof target.hasAttribute === 'function' &&
    target.hasAttribute(popupAttribute)
  );
}
