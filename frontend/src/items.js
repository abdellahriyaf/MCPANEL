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

// How many of an item fit in one slot in the game. Unknown (modded) items count as 64.
export function maxStack(id) {
  const n = id.replace(/^minecraft:/, '');
  if (/(_sword|_pickaxe|_axe|_shovel|_hoe|_spear|_helmet|_chestplate|_leggings|_boots|_horse_armor|_bed|_boat|_raft|minecart|_bucket|potion|_stew|_soup|music_disc_[a-z0-9_]+|shulker_box|bundle|_on_a_stick)$/.test(n)
    || /^(bed|boat|record_.*|bow|crossbow|trident|mace|shield|elytra|cake|saddle|shears|flint_and_steel|fishing_rod|totem_of_undying|enchanted_book|writable_book|spyglass|brush|goat_horn)$/.test(n)) return 1;
  return /^(ender_pearl|egg|blue_egg|brown_egg|snowball|bucket|sign|armor_stand|honey_bottle|written_book)$|_sign$|_banner$|^banner$/.test(n) ? 16 : 64;
}
