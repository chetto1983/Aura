/** Hands `blob` to the browser as a download named `filename`; revokes the object URL after. */
export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  try {
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
  } finally {
    URL.revokeObjectURL(url);
  }
}

/**
 * Extract the download filename from an RFC-6266 Content-Disposition value.
 * Prefers the unicode `filename*=UTF-8''…` extended param, falls back to the
 * `filename=`, quoted or a bare
 * token, then to the caller's fallback. Never throws: a
 * malformed header or bad percent-encoding degrades to the fallback.
 */
export function filenameFromContentDisposition(header: string | null, fallback: string): string {
  if (header === null || header.length === 0) return fallback;
  const extended = /filename\*=UTF-8''([^;]+)/i.exec(header)?.[1];
  if (extended !== undefined) {
    try {
      const decoded = decodeURIComponent(extended).trim();
      if (decoded.length > 0) return decoded;
    } catch {
      // fall through to the quoted form
    }
  }
  const plain = /filename=(?:"([^"]*)"|([^;\s"]+))/i.exec(header);
  const name = (plain?.[1] ?? plain?.[2])?.trim();
  return name !== undefined && name.length > 0 ? name : fallback;
}
