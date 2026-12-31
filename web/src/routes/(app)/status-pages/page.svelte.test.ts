/**
 * An incident update is published to the public page the moment it is posted, so
 * a double click must not post it twice.
 */
import { expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import type { Incident, StatusPage } from '#lib/api/index.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const page = {
	id: '1',
	slug: 'public',
	title: 'Example',
	description: '',
	footerText: '',
	theme: 'auto',
	published: true,
	allowIndexing: true,
	hasPassword: false,
	monitorIds: [],
	groups: [],
	monitors: []
} as unknown as StatusPage;
const incident = {
	id: '9',
	statusPageId: '1',
	title: 'outage',
	severity: 'minor',
	status: 'investigating',
	startedAt: '2026-01-01T00:00:00Z',
	monitorIds: [],
	updates: [],
	postmortem: ''
} as unknown as Incident;

let finish: (i: Incident) => void = () => {};
const addIncidentUpdate = vi.fn(() => new Promise<Incident>((r) => (finish = r)));
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return {
		...real,
		api: {
			...real.api,
			listStatusPages: async () => [page],
			listMonitors: async () => [],
			listIncidents: async () => [incident],
			getStatusPage: async () => page,
			addIncidentUpdate: () => addIncidentUpdate()
		}
	};
});

const { i18n, t } = await import('#lib/i18n/index.ts');
const { session } = await import('#lib/stores/session.svelte.ts');
const { default: Page } = await import('./+page.svelte');

it('posts an incident update once on a double click', async () => {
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
	await fireEvent.click(await screen.findByRole('button', { name: t('common.manage') }));
	await fireEvent.input(await screen.findByPlaceholderText(t('statusPages.updatePlaceholder')), {
		target: { value: 'looking into it' }
	});
	const post = screen.getByRole('button', { name: 'Post' });
	await fireEvent.click(post);
	await fireEvent.click(post);
	expect(addIncidentUpdate).toHaveBeenCalledTimes(1);

	finish(incident);
	await vi.waitFor(() => expect(post).not.toBeDisabled());
});
