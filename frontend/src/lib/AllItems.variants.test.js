import { render, fireEvent } from '@testing-library/svelte';
import { it, expect, vi } from 'vitest';
import AllItems from './AllItems.svelte';

it('shows enchanted books as tiles and gives the clicked level', async () => {
  const onmagic = vi.fn(async () => ({}));
  const reg = { items: [{ id: 'minecraft:enchanted_book', name: 'Enchanted Book' }], tabs: [], potions: [], enchantments: [{ id: 'minecraft:sharpness', name: 'Sharpness', maxLevel: 2 }] };
  const { getByRole } = render(AllItems, { reg, onmagic, ongrab: () => {} });
  await fireEvent.click(getByRole('button', { name: 'Sharpness II' }));
  expect(onmagic).toHaveBeenCalledWith({ kind: 'item', form: 'enchanted_book', key: 'minecraft:sharpness', level: 2, count: 1 });
});
