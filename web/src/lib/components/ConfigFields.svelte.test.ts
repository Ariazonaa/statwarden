/**
 * Switching the type keeps what the operator typed and drops what only the
 * previous type meant. Several keys (tls, database, port) exist in more than one
 * type with a different JSON type, and the server rejects the wrong one.
 */
import { describe, expect, it } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { configFromForm, monitorTypeSpecs } from '#lib/api/index.ts';
import ConfigFields from './ConfigFields.svelte';

const fieldsOf = (type: string) => monitorTypeSpecs.find((s) => s.type === type)!.fields;

async function switchType(from: string, to: string, typed: Record<string, unknown> = {}) {
	const config = $state<Record<string, unknown>>({ ...typed });
	const { rerender } = render(ConfigFields, { props: { fields: fieldsOf(from), config } });
	await tick();
	await rerender({ fields: fieldsOf(to), config });
	await tick();
	return configFromForm(fieldsOf(to), $state.snapshot(config));
}

describe('ConfigFields on a type switch', () => {
	it('replaces a value whose JSON type the new type cannot take', async () => {
		expect((await switchType('redis', 'mysql')).tls).toBe('false');
		expect((await switchType('mysql', 'redis')).tls).toBe(false);
		expect(await switchType('redis', 'postgres')).not.toHaveProperty('database');
	});

	it('moves an untouched default port along with the type', async () => {
		expect((await switchType('postgres', 'mysql')).port).toBe(3306);
	});

	it('keeps what was typed', async () => {
		const out = await switchType('postgres', 'mysql', { host: 'db.example.com', port: 6000 });
		expect(out).toMatchObject({ host: 'db.example.com', port: 6000 });
	});
});
