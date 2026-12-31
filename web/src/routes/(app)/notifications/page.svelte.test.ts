/**
 * Renaming a channel must leave its configuration alone. The server hides the
 * config on read, so the form can only say "unchanged" by omitting it, and the
 * defaults the config fields fill in on their own are not a change.
 */
import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import type { Notification } from '#lib/api/index.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

let stored: Notification;
const updateNotification = vi.fn(async (_id: string, i: Partial<Notification>) => ({
	...stored,
	...i,
	config: stored.config
}));
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			listNotifications: async () => [stored],
			updateNotification: (id: string, i: Partial<Notification>) => updateNotification(id, i)
		}
	};
});

const { i18n } = await import('#lib/i18n/index.ts');
const { session } = await import('#lib/stores/session.svelte.ts');
const { default: Page } = await import('./+page.svelte');

it.each(['smtp', 'ntfy', 'opsgenie', 'webhook', 'slack'])(
	'omits the config when a %s channel is only renamed',
	async (type) => {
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
		updateNotification.mockClear();
		stored = {
			id: '4',
			name: 'on call',
			type,
			isDefault: false,
			enabled: true,
			config: { $encrypted: true }
		} as unknown as Notification;
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Edit' }));
		await fireEvent.input(await screen.findByDisplayValue('on call'), {
			target: { value: 'night shift' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		await vi.waitFor(() => expect(updateNotification).toHaveBeenCalledTimes(1));
		const sent = updateNotification.mock.calls[0][1];
		expect(sent.name).toBe('night shift');
		expect(sent.config).toBeUndefined();
	}
);
