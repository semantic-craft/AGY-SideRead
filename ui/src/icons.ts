const paths = {
  book: '<path d="M12 7v14m0-14C9 4 6 3 2 3v16c4 0 7 1 10 3 3-2 6-3 10-3V3c-4 0-7 1-10 4Z"/>',
  file: '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Zm-1 0v6h6M8 13h8m-8 4h8"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>',
  back: '<path d="m12 19-7-7 7-7m-7 7h14"/>',
  list: '<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>',
  type: '<path d="M4 7V4h16v3M12 4v16m-4 0h8"/>',
  clip: '<path d="m21 11.5-8.8 8.8a5.3 5.3 0 0 1-7.5-7.5l9.5-9.5a3.5 3.5 0 0 1 5 5l-9.6 9.6a1.8 1.8 0 1 1-2.5-2.5L16 6.5"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5"/>',
  moon: '<path d="M20.9 13.3a9 9 0 0 1-10.2-10.2A9 9 0 1 0 20.9 13.3Z"/>',
  left: '<path d="m15 18-6-6 6-6"/>',
  right: '<path d="m9 18 6-6-6-6"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  close: '<path d="m18 6-12 12M6 6l12 12"/>',
  refresh: '<path d="M20 4v5h-5M4 20v-5h5M4.9 9a7.5 7.5 0 0 1 12.4-3L20 9M4 15l2.7 3a7.5 7.5 0 0 0 12.4-3"/>',
  note: '<path d="M20 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h5m-1 11 1-4 8-8a1.4 1.4 0 0 1 2 2l-8 8Z"/>',
  copy: '<rect width="13" height="13" x="8" y="8" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>',
  trash: '<path d="M3 6h18m-2 0-1 14H6L5 6m4 0V3h6v3m-5 4v6m4-6v6"/>',
  chat: '<path d="M21 11.5a8.4 8.4 0 0 1-9 8.5 9 9 0 0 1-3.6-.7L3 21l1.7-5.4a9 9 0 0 1-.7-3.6A8.4 8.4 0 0 1 12.5 3h.5a8 8 0 0 1 8 8Z"/>',
}

export function icon(name: keyof typeof paths, size = 14): string {
  return `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${paths[name]}</svg>`
}
