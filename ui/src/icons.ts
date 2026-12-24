import { colors } from './state.ts'
import type { Color } from './state.ts'

const colorLabels: Record<Color, string> = { amber: '琥珀', sage: '浅绿', sky: '天蓝', rose: '玫瑰' }
export const swatches = (current?: Color) => colors.map(color =>
  `<button type="button" class="swatch-dot${color === current ? ' is-selected' : ''}" data-color="${color}" aria-label="${colorLabels[color]}" aria-pressed="${color === current}" style="background:var(--sr-dot-${color})"></button>`,
).join('')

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
  up: '<path d="m18 15-6-6-6 6"/>',
  down: '<path d="m6 9 6 6 6-6"/>',
  close: '<path d="m18 6-12 12M6 6l12 12"/>',
  refresh: '<path d="M20 4v5h-5M4 20v-5h5M4.9 9a7.5 7.5 0 0 1 12.4-3L20 9M4 15l2.7 3a7.5 7.5 0 0 0 12.4-3"/>',
  note: '<path d="M20 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h5m-1 11 1-4 8-8a1.4 1.4 0 0 1 2 2l-8 8Z"/>',
  copy: '<rect width="13" height="13" x="8" y="8" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/>',
  trash: '<path d="M3 6h18m-2 0-1 14H6L5 6m4 0V3h6v3m-5 4v6m4-6v6"/>',
  chat: '<path d="M21 11.5a8.4 8.4 0 0 1-9 8.5 9 9 0 0 1-3.6-.7L3 21l1.7-5.4a9 9 0 0 1-.7-3.6A8.4 8.4 0 0 1 12.5 3h.5a8 8 0 0 1 8 8Z"/>',
  pin: '<path d="M12 17v5M9 10.8a2 2 0 0 1-1.1 1.8l-1.8.9A2 2 0 0 0 5 15.2V17h14v-1.8a2 2 0 0 0-1.1-1.7l-1.8-.9A2 2 0 0 1 15 10.8V6a1 1 0 0 1 1-1h1V3H7v2h1a1 1 0 0 1 1 1Z"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  fold: '<path d="m7 4 5 5 5-5M7 20l5-5 5 5M4 12h16"/>',
  unfold: '<path d="m7 9 5-5 5 5M7 15l5 5 5-5M4 12h16"/>',
  bookmark: '<path d="m19 21-7-5-7 5V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2Z"/>',
  cards: '<rect width="14" height="14" x="3" y="7" rx="2"/><path d="M7 7V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-2"/>',
  sparkles: '<path d="m12 3 1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9ZM5 3v4M3 5h4M19 17v4M17 19h4"/>',
  edit: '<path d="M12 20h9M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z"/>',
  minimize: '<path d="M5 12h14"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.5.5l2.8-2.8a5 5 0 0 0-7.1-7.1L11.7 5M14 11a5 5 0 0 0-7.5-.5l-2.8 2.8a5 5 0 0 0 7.1 7.1l1.5-1.5"/>',
  crop: '<path d="M6 2v14a2 2 0 0 0 2 2h14M18 22V8a2 2 0 0 0-2-2H2"/>',
  folder: '<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
  layout: '<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M15 3v18"/>',
  grip: '<circle cx="9" cy="6" r="1"/><circle cx="15" cy="6" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="9" cy="18" r="1"/><circle cx="15" cy="18" r="1"/>',
}

export type IconName = keyof typeof paths

export function icon(name: IconName, size = 14): string {
  return `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${paths[name]}</svg>`
}
