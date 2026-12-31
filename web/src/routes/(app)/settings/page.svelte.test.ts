/**
 * Revoking an API key or a session that fails must say so: the operator is
 * taking access away and would otherwise believe it is gone.
 */
import { beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';

const route = vi.hoisted(() => ({ s: '' }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({
	page: {
		params: {},
		get url() {
			return new URL(`http://localhost/settings?s=${route.s}`);
		}
	}
}));

const fail = () => Promise.reject({ title: 'Error', status: 503, detail: 'store unavailable' });
vi.mock('#lib/api/index.ts', async (importOriginal) => {
	const real = await importOriginal<typeof import('#lib/api/index.ts')>();
	return { ...real, api: { ...real.api, revokeApiKey: fail, revokeSession: fail } };
});

const { i18n } = await import('#lib/i18n/index.ts');
const { toast } = await import('#lib/design-system/index.ts');
const { session } = await import('#lib/stores/session.svelte.ts');
const { default: Page } = await import('./+page.svelte');

beforeEach(() => {
	Element.prototype.scrollIntoView = () => {};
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
});

it.each(['api-keys', 'sessions'])('reports a failed revoke in %s', async (s) => {
	route.s = s;
	const error = vi.spyOn(toast, 'error').mockClear();
	render(Page);
	await fireEvent.click((await screen.findAllByRole('button', { name: 'Revoke' }))[0]);
	await waitFor(() => expect(error).toHaveBeenCalledWith('store unavailable'));
});
