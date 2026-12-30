import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import Confirm from './Confirm.svelte';

describe('Confirm', () => {
  it('calls the right handler', async () => {
    const yes = vi.fn(), no = vi.fn();
    render(Confirm, { title: 'Sure?', body: 'Really', action: 'Do it', onYes: yes, onNo: no });
    await fireEvent.click(screen.getByRole('button', { name: 'Do it' }));
    expect(yes).toHaveBeenCalledOnce();
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(no).toHaveBeenCalledOnce();
  });
});
