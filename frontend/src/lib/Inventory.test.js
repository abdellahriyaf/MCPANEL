import { describe, it, expect } from 'vitest';
import { cleanup, render, screen, fireEvent } from '@testing-library/svelte';
import Inventory from './Inventory.svelte';

const iv = {
  items: [{ slot: 0, id: 'minecraft:diamond_sword', count: 1 }, { slot: 1, id: 'minecraft:cooked_beef', count: 64 }, { slot: 103, id: 'minecraft:iron_helmet', count: 1 }, { slot: -106, id: 'minecraft:shield', count: 1 }],
  enderChest: [{ slot: 4, id: 'minecraft:diamond', count: 12 }],
  health: 14, food: 20, xpLevel: 7, gameMode: 0, saved: '2026-01-01T00:00:00Z',
};

describe('Inventory', () => {
  it('shows hotbar, armor, off hand and counts', () => {
    render(Inventory, { iv });
    expect(screen.getByLabelText('Diamond Sword')).toBeInTheDocument();
    expect(screen.getByLabelText('Cooked Beef × 64')).toBeInTheDocument();
    expect(screen.getByLabelText('Iron Helmet')).toBeInTheDocument();
    expect(screen.getByLabelText('Shield')).toBeInTheDocument();
    expect(screen.getByText('64')).toBeInTheDocument();
    expect(screen.getByText(/Survival/)).toBeInTheDocument();
  });
  it('has 36 + 4 + 1 slots and empty ones are labelled', () => {
    const { container } = render(Inventory, { iv });
    expect(container.querySelectorAll('.slot').length).toBe(41);
    expect(screen.queryByLabelText('Helmet (empty)')).toBeNull(); // helmet slot is filled
    expect(screen.getAllByLabelText('Chestplate (empty)').length).toBe(1);
  });
  it('switches to the ender chest', async () => {
    const { container } = render(Inventory, { iv });
    await fireEvent.click(screen.getByRole('tab', { name: 'Ender chest' }));
    expect(screen.getByLabelText('Diamond × 12')).toBeInTheDocument();
    expect(container.querySelectorAll('.slot').length).toBe(27);
  });
  it('uses a custom texture when one is supplied', () => {
    const { container } = render(Inventory, { iv, custom: ['diamond_sword'] });
    expect(container.querySelector('img[src="/api/item-assets/diamond_sword.png?v=7"]')).not.toBeNull();
  });
  it('shows when the data was saved', () => {
    render(Inventory, { iv });
    expect(screen.getByText(/last save \(2026-01-01T00:00:00Z\)/)).toBeInTheDocument();
  });
});

describe('nested items', () => {
  const nested = { ...iv, items: [{ slot: 0, id: 'minecraft:shulker_box', count: 1, kind: 'box', items: [{ slot: 4, id: 'minecraft:bundle', count: 1, kind: 'bundle', items: [{ slot: 0, id: 'minecraft:apple', count: 7 }] }] }] };
  it('opens boxes and bundles, saves with the full path and collapses', async () => {
    const sent = [];
    render(Inventory, { iv: nested, onset: async (b) => sent.push(b) });
    expect(screen.queryByLabelText('Apple × 7')).toBeNull();
    for (const name of ['Shulker Box', 'Bundle']) { // real mouse clicks open them
      await fireEvent.mouseDown(screen.getByLabelText(name), { button: 0 });
      await fireEvent.mouseUp(screen.getByLabelText(name), { button: 0 });
    }
    await fireEvent.click(screen.getByLabelText('Apple × 7'));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove' }));
    expect(sent[0]).toEqual({ ender: false, path: [0, 4, 0], id: '', count: 0 });
    await fireEvent.click(screen.getByRole('button', { name: 'Collapse Shulker Box' }));
    expect(screen.queryByLabelText('Bundle')).toBeNull();
  });
  it('moves a whole stack by press and release', async () => {
    const sent = [];
    render(Inventory, { iv, onset: async (b) => sent.push(b) });
    await fireEvent.mouseDown(screen.getByLabelText('Diamond Sword'), { button: 0 });
    await fireEvent.mouseUp(screen.getByLabelText('Chestplate (empty)'), { button: 0 });
    expect(sent[0]).toEqual({ from: { ender: false, path: [0] }, ender: false, path: [102] });
  });
  it('takes half with right click and drops one per slot on right drag', async () => {
    const sent = [];
    const stack = { ...iv, items: [{ slot: 0, id: 'minecraft:dirt', count: 8 }] };
    const { container } = render(Inventory, { iv: stack, onset: async (b) => sent.push(b) });
    const slots = container.querySelectorAll('[aria-label="Main inventory"] .slot');
    await fireEvent.mouseDown(screen.getByLabelText('Dirt × 8'), { button: 2 });
    await fireEvent.mouseUp(window, { button: 2 });
    await fireEvent.mouseDown(slots[0], { button: 2 });
    await fireEvent.mouseEnter(slots[1]);
    await fireEvent.mouseEnter(slots[2]);
    await fireEvent.mouseUp(window, { button: 2 });
    expect(sent).toHaveLength(1);
    expect(sent[0].count).toBe(1);
    expect(sent[0].to.map((t) => t.path[0])).toEqual([9, 10, 11]);
  });
});

describe('game mouse', () => {
  const two = { ...iv, items: [{ slot: 0, id: 'minecraft:dirt', count: 9 }] };
  const setup = () => {
    const sent = [];
    const r = render(Inventory, { iv: two, onset: async (b) => sent.push(b) });
    return { sent, main: r.container.querySelectorAll('[aria-label="Main inventory"] .slot'), src: () => screen.getByLabelText('Dirt × 9') };
  };
  it('shares evenly on left drag', async () => {
    const { sent, main, src } = setup();
    await fireEvent.mouseDown(src(), { button: 0 });
    await fireEvent.mouseUp(src(), { button: 0 });
    await new Promise((r) => setTimeout(r, 320));
    await fireEvent.mouseDown(main[0], { button: 0 });
    await fireEvent.mouseEnter(main[1]);
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent[0].count).toBe(4);
    expect(sent[0].to.map((t) => t.path[0])).toEqual([9, 10]);
  });
  it('collects on double click', async () => {
    const { sent, src } = setup();
    for (let i = 0; i < 2; i++) await fireEvent.mouseDown(src(), { button: 0 });
    expect(sent[0]).toEqual({ from: { ender: false, path: [0] }, collect: true });
  });
  it('moves with shift click and number keys', async () => {
    const { sent, main, src } = setup();
    await fireEvent.mouseDown(src(), { button: 0, shiftKey: true });
    expect(sent[0]).toEqual({ from: { ender: false, path: [0] }, ender: false, path: [9] });
    await fireEvent.mouseEnter(main[3]);
    await new Promise((r) => setTimeout(r, 10));
    await fireEvent.keyDown(window, { key: '1' });
    expect(sent[1]).toEqual({ from: { ender: false, path: [0] }, ender: false, path: [12] });
  });
});

describe('drag over the source slot', () => {
  it('gives the source its share', async () => {
    const sent = [];
    const { container } = render(Inventory, { iv: { ...iv, items: [{ slot: 0, id: 'minecraft:dirt', count: 9 }] }, onset: async (b) => sent.push(b) });
    const main = container.querySelectorAll('[aria-label="Main inventory"] .slot');
    const src = screen.getByLabelText('Dirt × 9');
    await fireEvent.mouseDown(src, { button: 0 });
    await fireEvent.mouseUp(src, { button: 0 });
    await new Promise((r) => setTimeout(r, 320));
    await fireEvent.mouseDown(src, { button: 0 });
    await fireEvent.mouseEnter(main[0]);
    await fireEvent.mouseEnter(main[1]);
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent[0].count).toBe(3);
    expect(sent[0].to.map((t) => t.path[0])).toEqual([9, 10]);
  });
});

describe('drag preview', () => {
  it('keeps the source and shows ghosts before anything is sent', async () => {
    const sent = [];
    const { container } = render(Inventory, { iv: { ...iv, items: [{ slot: 0, id: 'minecraft:dirt', count: 9 }] }, onset: async (b) => sent.push(b) });
    const main = container.querySelectorAll('[aria-label="Main inventory"] .slot');
    await fireEvent.mouseDown(screen.getByLabelText('Dirt × 9'), { button: 2 });
    await fireEvent.mouseUp(window, { button: 2 });
    await fireEvent.mouseDown(main[0], { button: 2 });
    await fireEvent.mouseEnter(main[1]);
    expect(container.querySelectorAll('img.preview').length).toBe(2);
    expect(screen.getByLabelText('Dirt × 9').textContent).toContain('4');
    expect(sent).toHaveLength(0);
  });
});

describe('picked stack', () => {
  it('leaves the slot looking empty and skips slots with other items', async () => {
    const sent = [];
    const items = [{ slot: 0, id: 'minecraft:dirt', count: 8 }, { slot: 10, id: 'minecraft:bow', count: 1 }];
    const { container } = render(Inventory, { iv: { ...iv, items }, onset: async (b) => sent.push(b) });
    const main = container.querySelectorAll('[aria-label="Main inventory"] .slot');
    const src = screen.getByLabelText('Dirt × 8');
    await fireEvent.mouseDown(src, { button: 0 });
    await fireEvent.mouseUp(src, { button: 0 });
    expect(src.querySelector('img')).toBeNull();
    await new Promise((r) => setTimeout(r, 320));
    await fireEvent.mouseDown(main[0], { button: 0 });
    await fireEvent.mouseEnter(main[1]);
    await fireEvent.mouseEnter(main[2]);
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent[0].to.map((t) => t.path[0])).toEqual([9, 11]);
    expect(sent[0].count).toBe(4);
  });
});

const reg = {
  source: 'export', mcVersion: '1.21.1', items: [
    { id: 'minecraft:diamond_sword', name: 'Diamond Sword', icon: 'minecraft.diamond_sword' },
    { id: 'minecraft:diamond_boots', name: 'Diamond Boots', icon: 'minecraft.diamond_boots' },
    { id: 'minecraft:enchanted_book', name: 'Enchanted Book', icon: 'minecraft.enchanted_book' },
  ],
  tabs: [{ id: 'minecraft:combat', name: 'Combat', items: ['minecraft:diamond_sword', 'minecraft:diamond_boots'] }],
  enchantments: [
    { id: 'minecraft:sharpness', name: 'Sharpness', maxLevel: 5, supported: ['minecraft:diamond_sword'], exclusive: ['minecraft:smite'] },
    { id: 'minecraft:smite', name: 'Smite', maxLevel: 5, supported: ['minecraft:diamond_sword'], exclusive: ['minecraft:sharpness'] },
    { id: 'minecraft:feather_falling', name: 'Feather Falling', maxLevel: 4, supported: ['minecraft:diamond_boots'] },
    { id: 'minecraft:unbreaking', name: 'Unbreaking', maxLevel: 3, supported: ['minecraft:diamond_sword', 'minecraft:diamond_boots'] },
  ],
  effects: [
    { id: 'minecraft:speed', name: 'Speed', category: 'beneficial' },
    { id: 'minecraft:night_vision', name: 'Night Vision', category: 'beneficial' },
  ],
  potions: [
    { id: 'minecraft:swiftness', name: 'Potion of Swiftness', effects: [{ effect: 'minecraft:speed', seconds: 180, level: 1 }] },
    { id: 'minecraft:night_vision', name: 'Potion of Night Vision', effects: [{ effect: 'minecraft:night_vision', seconds: 3600, level: 1 }] },
  ],
  notes: [], missingIcons: [],
};

describe('owner tools safety', () => {
  const ownerInv = { ...iv, items: [{ slot: 0, id: 'minecraft:diamond_sword', count: 1 }, { slot: 10, id: 'minecraft:diamond_boots', count: 1 }] };
  const setup = (extra = {}) => {
    const sent = [];
    const r = render(Inventory, { iv: ownerInv, server: 's1', reg, onset: async (b) => sent.push(b), onmagic: async (b) => { sent.push(b); return { ok: true, online: true }; }, ...extra });
    return { sent, ...r };
  };
  const slotLabel = (name) => screen.getByLabelText(name, { selector: 'button.slot' });
  it('drops the chosen slot when the inventory changes there', async () => {
    const { component } = setup();
    await fireEvent.click(slotLabel('Diamond Sword'));
    expect(screen.getByText('Enchant Diamond Sword')).toBeInTheDocument();
    await component.$set({ iv: { ...ownerInv, items: [{ slot: 0, id: 'minecraft:dirt', count: 1 }, { slot: 10, id: 'minecraft:diamond_boots', count: 1 }] } });
    expect(screen.queryByText('Enchant Diamond Sword')).toBeNull();
  });
  it('keeps the chosen item and its new enchantments across a refresh', async () => {
    const { component } = setup();
    await fireEvent.click(slotLabel('Diamond Sword'));
    await component.$set({ iv: { ...ownerInv, items: [{ slot: 0, id: 'minecraft:diamond_sword', count: 1, enchants: { 'minecraft:sharpness': 3 } }, { slot: 10, id: 'minecraft:diamond_boots', count: 1 }] } });
    expect(screen.getByText('Enchant Diamond Sword')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Sharpness 3' }).getAttribute('aria-pressed')).toBe('true');
  });
  it('asks for confirmation before enchanting and sends the full slot path', async () => {
    const { sent } = setup();
    await fireEvent.click(slotLabel('Diamond Sword'));
    await fireEvent.click(screen.getByRole('button', { name: 'Sharpness 5' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Apply enchantment' }));
    expect(sent).toHaveLength(0);
    expect(screen.getByRole('heading', { name: 'Enchant Diamond Sword?' })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Enchant' }));
    expect(sent[0]).toEqual({ kind: 'enchant', slot: 0, ender: false, path: [0], id: 'minecraft:diamond_sword', count: 1, enchants: { 'minecraft:sharpness': 5 } });
  });
  it('only lists enchantments from the server list that fit the item', async () => {
    setup();
    await fireEvent.click(slotLabel('Diamond Boots'));
    expect(screen.getByRole('button', { name: 'Feather Falling' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Unbreaking' })).toBeInTheDocument();
    expect(screen.queryByLabelText('Sharpness')).toBeNull();
    expect(screen.getByRole('button', { name: 'Feather Falling' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Feather Falling 4' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Feather Falling 5' })).toBeNull();
  });
  it('refuses levels above the server maximum and clears conflicting enchantments', async () => {
    const { sent } = setup();
    await fireEvent.click(slotLabel('Diamond Sword'));
    expect(screen.queryByRole('button', { name: 'Sharpness 6' })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Sharpness 5' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Smite' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Smite 2' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Sharpness' }));
    expect(screen.getByRole('button', { name: 'Sharpness 5' }).getAttribute('aria-pressed')).toBe('false');
    await fireEvent.click(screen.getByRole('button', { name: 'Apply enchantment' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Enchant' }));
    expect(sent[0].enchants).toEqual({ 'minecraft:smite': 2 });
  });
  it('says when no enchantment data is loaded instead of guessing', async () => {
    setup({ reg: { ...reg, enchantments: [], notes: ['Enchantments are code, not data in the game files.'] } });
    await fireEvent.click(slotLabel('Diamond Sword'));
    expect(screen.getByText(/no enchantment list is loaded/)).toBeInTheDocument();
    expect(screen.getAllByText(/Enchantments are code, not data in the game files\./).length).toBeGreaterThan(0);
    expect(screen.queryByLabelText('Sharpness')).toBeNull();
  });
  const click = async (el, button = 0) => { await fireEvent.mouseDown(el, { button }); await fireEvent.mouseUp(el, { button }); await fireEvent.mouseUp(window, { button }); };
  const mainOf = (c) => c.querySelectorAll('[aria-label="Main inventory"] .slot');
  const settle = () => new Promise((r) => setTimeout(r, 20));
  it('owner left click picks the stack up, hides it in its slot and selects it; Esc puts it back', async () => {
    const { sent } = setup({ inspect: true });
    const slot = slotLabel('Diamond Sword');
    await click(slot);
    expect(screen.getByText('Enchant Diamond Sword')).toBeInTheDocument();
    expect(document.querySelector('.cursor')).not.toBeNull();
    expect(slot.querySelector('img')).toBeNull();
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(document.querySelector('.cursor')).toBeNull();
    expect(slot.querySelector('img')).not.toBeNull();
    expect(sent).toHaveLength(0);
  });
  it('dragging from one slot to another moves the whole stack without spreading over slots passed', async () => {
    const { container, sent } = setup({ inspect: true });
    const main = mainOf(container);
    await fireEvent.mouseDown(slotLabel('Diamond Sword'), { button: 0 });
    for (const i of [2, 3, 5]) await fireEvent.mouseEnter(main[i]);
    expect(main[2].querySelector('img')).toBeNull();
    await fireEvent.mouseUp(main[5], { button: 0 });
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent).toEqual([{ from: { ender: false, path: [0] }, ender: false, path: [14] }]);
  });
  it('letting go between slots keeps the stack on the mouse and changes nothing', async () => {
    const { container, sent } = setup({ inspect: true });
    await fireEvent.mouseDown(slotLabel('Diamond Sword'), { button: 0 });
    for (const i of [2, 3]) await fireEvent.mouseEnter(mainOf(container)[i]);
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent).toHaveLength(0);
    expect(document.querySelector('.cursor')).not.toBeNull();
  });
  it('middle click copies a full stack and writes it only when put down', async () => {
    const { container, sent } = setup({ inspect: true });
    const main = mainOf(container);
    await click(slotLabel('Diamond Sword'), 1);
    expect(document.querySelector('.cursor')).not.toBeNull();
    expect(slotLabel('Diamond Sword').querySelector('img')).not.toBeNull();
    expect(sent).toHaveLength(0);
    await click(main[5]);
    await settle();
    expect(sent).toEqual([{ ender: false, path: [14], id: 'minecraft:diamond_sword', count: 1 }]);
    expect(document.querySelector('.cursor')).toBeNull();
  });
  it('a copied stack can be dragged with the middle button, and Esc drops the copy', async () => {
    const dirt = { ...iv, items: [{ slot: 0, id: 'minecraft:dirt', count: 3 }] };
    const sent = [];
    const { container } = render(Inventory, { iv: dirt, inspect: true, onset: async (b) => sent.push(b) });
    const main = mainOf(container);
    await click(screen.getByLabelText('Dirt × 3'), 1);
    await fireEvent.mouseDown(main[0], { button: 1 });
    await fireEvent.mouseEnter(main[1]);
    await fireEvent.mouseUp(window, { button: 1 });
    await settle();
    expect(sent.map((b) => [b.path[0], b.count])).toEqual([[9, 64], [10, 64]]);
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(document.querySelector('.cursor')).toBeNull();
    expect(sent).toHaveLength(2);
  });
  it('middle click refuses items with extra data and does nothing for staff', async () => {
    const potion = { ...iv, items: [{ slot: 0, id: 'minecraft:potion', count: 1, data: true }] };
    render(Inventory, { iv: potion, inspect: true, onset: async () => {} });
    await click(screen.getByLabelText('Potion'), 1);
    expect(document.querySelector('.cursor')).toBeNull();
    expect(screen.getByRole('alert').textContent).toContain('extra data');
    cleanup();
    render(Inventory, { iv, onset: async () => {} });
    await click(screen.getByLabelText('Diamond Sword'), 1);
    expect(document.querySelector('.cursor')).toBeNull();
  });
  it('Shift+click and dropping onto a stack only ever ask for what fits', async () => {
    const dirt = { ...iv, items: [{ slot: 0, id: 'minecraft:dirt', count: 64 }, { slot: 9, id: 'minecraft:dirt', count: 60 }] };
    const sent = [];
    const { container } = render(Inventory, { iv: dirt, onset: async (b) => sent.push(b) });
    await fireEvent.mouseDown(screen.getByLabelText('Dirt × 64'), { button: 0, shiftKey: true });
    await settle();
    const nine = { ender: false, path: [9] };
    expect(sent[0]).toEqual({ from: { ender: false, path: [0] }, ...nine, to: [nine], count: 4 });
    expect(sent[1]).toEqual({ from: { ender: false, path: [0] }, ender: false, path: [10], to: [{ ender: false, path: [10] }], count: 60 });
    await fireEvent.mouseUp(window, { button: 0 });
    sent.length = 0;
    await click(screen.getByLabelText('Dirt × 64'));
    await click(mainOf(container)[0]);
    await settle();
    expect(sent).toEqual([{ from: { ender: false, path: [0] }, ...nine, to: [nine], count: 4 }]);
  });
  it('inspect mode still supports Shift+click and right click', async () => {
    const { container, sent } = setup({ inspect: true });
    const main = container.querySelectorAll('[aria-label="Main inventory"] .slot');
    await fireEvent.mouseDown(slotLabel('Diamond Sword'), { button: 0, shiftKey: true });
    expect(sent[0]).toEqual({ from: { ender: false, path: [0] }, ender: false, path: [9] });
    await new Promise((r) => setTimeout(r, 20));
    // right click picks the item up instead of inspecting it, then a left click drops it on another slot
    await fireEvent.mouseDown(slotLabel('Diamond Boots'), { button: 2 });
    expect(document.querySelector('.cursor')).not.toBeNull();
    await fireEvent.mouseDown(main[5], { button: 0 });
    await fireEvent.mouseUp(main[5], { button: 0 });
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent[1]).toEqual({ from: { ender: false, path: [10] }, ender: false, path: [14] });
  });
  it('shows only items from the server registry, with tabs, pages and export icons', async () => {
    const { container } = setup({ inspect: true });
    const grid = container.querySelector('.area-items .grid');
    expect(grid.querySelector('button[aria-label="Diamond Sword"]')).not.toBeNull();
    expect(grid.querySelector('button[aria-label="Diamond Pickaxe"]')).toBeNull();
    expect(grid.querySelector('img').getAttribute('src')).toBe('/api/instances/s1/registry/icon/minecraft.diamond_sword');
    expect(screen.getByRole('tab', { name: 'Combat' })).toBeInTheDocument();
    await fireEvent.input(screen.getByLabelText('Search items'), { target: { value: 'boots' } });
    expect(grid.querySelector('button[aria-label="Diamond Boots"]')).not.toBeNull();
    expect(grid.querySelector('button[aria-label="Diamond Sword"]')).toBeNull();
    expect(screen.getByText('1 items')).toBeInTheDocument();
  });
  it('places registry items and can remove an old export', async () => {
    const rm = [];
    const { container, sent } = setup({ inspect: true, onremove: async () => rm.push(true) });
    const item = () => container.querySelector('.area-items .grid button[aria-label="Diamond Sword"]');
    // drag from the list and release outside every slot
    await fireEvent.mouseDown(item(), { button: 0 });
    await fireEvent.mouseMove(window, { clientX: 300, clientY: 300 });
    await fireEvent.mouseUp(window, { button: 0 });
    expect(screen.queryByText(/Placing Diamond Sword/)).toBeNull();
    // plain click keeps it armed (click-then-click), with a visible Cancel button
    await fireEvent.mouseDown(item(), { button: 0 });
    await fireEvent.mouseUp(window, { button: 0 });
    expect(screen.getByText(/Placing Diamond Sword/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(screen.queryByText(/Placing Diamond Sword/)).toBeNull();
    // keyboard activation also picks an item; then click a slot to place it
    await fireEvent.click(item());
    expect(screen.getByText(/Placing Diamond Sword/)).toBeInTheDocument();
    const slot = screen.getByLabelText('Chestplate (empty)', { selector: 'button.slot' });
    await fireEvent.mouseDown(slot, { button: 0 });
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent).toEqual([{ ender: false, path: [102], id: 'minecraft:diamond_sword', count: 1 }]);
    await fireEvent.click(screen.getByRole('button', { name: 'Remove uploaded export' }));
    expect(rm).toHaveLength(1);
  });
  it('gives effects and potions from the server registry, queues offline and cancels queued effects', async () => {
    const calls = [], cancels = [];
    const queue = [{ id: 'q1', effect: 'minecraft:speed', seconds: 60, level: 2, createdAt: '2026-12-27T10:00:00Z' }];
    const { container } = setup({ inspect: true, queue, oncancel: async (id) => cancels.push(id), onmagic: async (b) => { calls.push(b); return { ok: true, online: false, queued: 1 }; } });
    expect(screen.getByRole('button', { name: 'Speed' }).getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(screen.getByRole('button', { name: '1:30' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Give effect' }));
    expect(screen.getByRole('heading', { name: 'Give Speed 1 to the player?' })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Give' }));
    expect(calls[0]).toEqual({ kind: 'effect', effect: 'minecraft:speed', seconds: 90, level: 1 });
    expect(screen.getByText(/added to the login queue \(1 effect\)/)).toBeInTheDocument();
    expect(container.querySelector('.effects .queue li').textContent).toContain('Speed 2 · 60s');
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel Speed 2' }));
    expect(cancels).toEqual(['q1']);
    await fireEvent.click(screen.getByRole('tab', { name: 'Potion' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Give potion' }));
    expect(screen.getByText('Speed 1 (180s)')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('button', { name: 'Give' }));
    expect(calls[1]).toEqual({ kind: 'potion', potion: 'minecraft:swiftness' });
    await fireEvent.click(screen.getByRole('tab', { name: 'Effect' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove all effects' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Remove all' }));
    expect(calls[2]).toEqual({ kind: 'effect', effect: '', seconds: 0, level: 0 });
  });
  it('says when effect data is missing instead of guessing', () => {
    setup({ inspect: true, reg: { ...reg, effects: [], potions: [], notes: ['Effects and potions are code, not data in the game files.'] } });
    expect(screen.getByText(/no effect list is loaded/)).toBeInTheDocument();
    expect(screen.getAllByText(/Effects and potions are code, not data in the game files\./).length).toBeGreaterThan(0);
    expect(screen.queryByRole('group', { name: 'Effect' })).toBeNull();
  });
});

describe('drag starting on another item', () => {
  it('does not use up one of the shares', async () => {
    const sent = [];
    const items = [{ slot: 0, id: 'minecraft:dirt', count: 2 }, { slot: 9, id: 'minecraft:bow', count: 1 }];
    const { container } = render(Inventory, { iv: { ...iv, items }, onset: async (b) => sent.push(b) });
    const main = container.querySelectorAll('[aria-label="Main inventory"] .slot');
    const src = screen.getByLabelText('Dirt × 2');
    await fireEvent.mouseDown(src, { button: 0 });
    await fireEvent.mouseUp(src, { button: 0 });
    await new Promise((r) => setTimeout(r, 320));
    await fireEvent.mouseDown(main[0], { button: 0 });
    await fireEvent.mouseEnter(main[1]);
    await fireEvent.mouseEnter(main[2]);
    await fireEvent.mouseUp(window, { button: 0 });
    expect(sent[0].to.map((t) => t.path[0])).toEqual([10, 11]);
  });
});
