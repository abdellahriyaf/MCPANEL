import { describe, it, expect } from 'vitest';
import { itemIcon, itemName, slotMap } from './items.js';

describe('items', () => {
  it('names items like the game', () => expect(itemName('minecraft:diamond_sword')).toBe('Diamond Sword'));
  it('maps slots', () => expect(slotMap([{ slot: 3, id: 'a', count: 1 }])[3].id).toBe('a'));
  it('uses game pictures only', () => {
    expect(itemIcon('mod:thing')).toContain('/api/item-assets/mod.thing.png');
  });
});
