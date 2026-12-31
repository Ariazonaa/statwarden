/**
 * Every check arrives twice while a monitor is open: once on dashboard:all for
 * the list, once on monitor:{id} for this page. The two must not write into the
 * same object, or the per-check bar counts each check twice.
 */
import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import type { Monitor } from '#lib/api/index.ts';
import type { WsEnvelope } from '#lib/ws/store.svelte.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}) }));
vi.mock('$app/state', () => ({
	page: { url: new URL('http://localhost/monitors/1'), params: { id: '1' } }
}));
vi.mock('#lib/design-system/charts/LineChart.svelte', () => ({ default: () => {} }));

const handlers = new Set<(env: WsEnvelope) => void>();
vi.mock('#lib/ws/store.svelte.ts', () => ({
	ws: {
		on: (h: (env: WsEnvelope) => void) => {
			handlers.add(h);
			return () => handlers.delete(h);
		},
		onReconnect: () => () => {},
		subscribe: () => () => {}
	}
}));

const monitor = (over: Partial<Monitor> = {}): Monitor =>
	({
		id: '1',
		name: 'API',
		type: 'http',
		status: 'up',
		active: true,
		interval: 60,
		config: {},
		sparkline: [],
		recentBeats: ['up'],
		tagIds: [],
		notificationIds: [],
		...over
	}) as unknown as Monitor;

vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			getMonitor: async () => monitor(),
			listMonitors: async () => [monitor()],
			listTags: async () => [],
			events: async () => [],
			heartbeats: async () => [],
			certificateOverview: async () => [],
			pauseMonitor: async () => monitor({ active: false, status: 'paused' }),
			resumeMonitor: async () => monitor()
		}
	};
});

const { i18n } = await import('#lib/i18n/index.ts');
const { session } = await import('#lib/stores/session.svelte.ts');
const { monitors } = await import('#lib/stores/monitors.svelte.ts');
const { default: Page } = await import('./+page.svelte');

it('counts a check once in the list after the monitor was paused and resumed', async () => {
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
	await monitors.load();
	const stop = monitors.activate();
	render(Page);
	await fireEvent.click(await screen.findByRole('button', { name: 'Pause' }));
	await fireEvent.click(await screen.findByRole('button', { name: 'Resume' }));
	await screen.findByRole('button', { name: 'Pause' });
	await vi.waitFor(() => expect(handlers.size).toBe(2));

	const data = { monitorId: '1', status: 'down', checkedAt: '2026-01-01T00:00:00Z' };
	for (const topic of ['dashboard:all', 'monitor:1'])
		for (const h of handlers) h({ type: 'heartbeat', topic, data });

	expect(monitors.get('1')!.recentBeats).toEqual(['up', 'down']);
	stop();
});
