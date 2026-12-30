export const shortId = (id) => String(id || '').replace(/^minecraft:/, '');
export const itemName = (id) => shortId(id).split('_').map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(' ').replace(/^.*?:/, '');
// Item pictures are only ever the game's own; a missing one stays blank.
export const itemIcon = (id) => assetURL(shortId(id).replace(':', '.'));

// Slot layout of a player's inventory file.
export const HOTBAR = [0, 1, 2, 3, 4, 5, 6, 7, 8];
export const MAIN = Array.from({ length: 27 }, (_, i) => 9 + i);
export const ARMOR = [{ slot: 103, label: 'Helmet' }, { slot: 102, label: 'Chestplate' }, { slot: 101, label: 'Leggings' }, { slot: 100, label: 'Boots' }];
export const OFFHAND = [-106, 150];
export const slotMap = (items) => { const m = {}; for (const it of items || []) m[it.slot] = it; return m; };
export const MODES = ['Survival', 'Creative', 'Adventure', 'Spectator'];

// The server whose mod and game pictures the inventory shows.
let artServer = '';
export const setArtServer = (id) => (artServer = id);
export const assetURL = (name) => `/api/item-assets/${name}.png?v=7${artServer ? `&server=${encodeURIComponent(artServer)}` : ''}`;
