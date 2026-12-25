// @vitest-environment node
import { expect, test } from 'vitest';
import userNav from '../../fixtures/nav-user.json';
import type { NavArea } from '#lib/api/console.ts';
import { phoneMoreEntries } from '#lib/shell/phone-nav.ts';

test('phoneMoreEntries lists every personal page beyond the Quiet web caller, including server phone-caller id', () => {
	expect(phoneMoreEntries(userNav as NavArea[]).map((e) => e.id)).toEqual(['meetings', 'status', 'calls']);
});
