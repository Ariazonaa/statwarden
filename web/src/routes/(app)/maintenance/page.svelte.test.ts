/**
 * Editing a recurring window must not unbound its series. The editor has no
 * fields for the bounds, and the update is full-replace, so what the form cannot
 * show it has to carry.
 */
import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import type { MaintenanceWindow } from '#lib/api/index.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const window_: MaintenanceWindow = {
	id: '3',
	title: 'patch night',
	monitorIds: [],
	strategy: 'recurring',
	startsAt: '2026-01-01T00:00:00Z',
	endsAt: '2026-03-31T00:00:00Z',
	recurrence: { weekdays: [1], start: '02:00', durationMinutes: 60 },
	timezone: 'UTC',
	active: true
};
const updateMaintenance = vi.fn(async (_id: string, i: Partial<MaintenanceWindow>) => ({
	...window_,
	...i
}));
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			listMaintenance: async () => [window_],
			listMonitors: async () => [],
			updateMaintenance: (id: string, i: Partial<MaintenanceWindow>) => updateMaintenance(id, i)
		}
	};
});

const { i18n } = await import('#lib/i18n/index.ts');
const { session } = await import('#lib/stores/session.svelte.ts');
const { default: Page } = await import('./+page.svelte');

it('keeps the bounds of a recurring series when something else is edited', async () => {
	i18n.setLocale('en', { persist: false });
	session.setUser({
		id: '1',
		username: 'ops',
		email: 'ops@example.com',
		role: 'admin',
		totpEnabled: false,
		disabled: false,
		createdAt: '2026-01-01T00:00:00Z'
	});
	render(Page);
	await fireEvent.click(await screen.findByRole('button', { name: 'Edit' }));
	await fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
	await vi.waitFor(() => expect(updateMaintenance).toHaveBeenCalledTimes(1));
	expect(updateMaintenance.mock.calls[0][1]).toMatchObject({
		strategy: 'recurring',
		startsAt: '2026-01-01T00:00:00Z',
		endsAt: '2026-03-31T00:00:00Z'
	});
});
