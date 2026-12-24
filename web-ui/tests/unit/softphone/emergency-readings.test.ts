// @vitest-environment node
/**
 * The web caller reads every dialled string of the server's readings
 * (numbering/testdata/emergency_readings.json, which the server's own code
 * writes) as the server does, by the server's list of each country
 * (P158a (5)): the send key, pauses, tones, an extension, codes before the
 * number, and the strings that only look like one.
 */
import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, test } from 'vitest';
import { emergencyNumber } from '../../../src/lib/softphone/emergency.ts';

const forms = JSON.parse(
	fs.readFileSync(
		path.resolve(__dirname, '../../../../neopbx-server/numbering/testdata/emergency_forms.json'),
		'utf8'
	)
) as Record<string, Record<string, string>>;
const readings = JSON.parse(
	fs.readFileSync(
		path.resolve(__dirname, '../../../../neopbx-server/numbering/testdata/emergency_readings.json'),
		'utf8'
	)
) as Record<string, Record<string, string>>;

describe('the server readings', () => {
	for (const [country, rows] of Object.entries(readings)) {
		test(`${country}: every dialled string as the server reads it`, () => {
			const f = forms[country]!;
			const list = { country, numbers: [...new Set(Object.values(f))], forms: f };
			const wrong: string[] = [];
			for (const [dialled, want] of Object.entries(rows)) {
				const got = emergencyNumber(dialled, list);
				if ((got ?? '') !== want) wrong.push(`"${dialled}": ${got}, the server ${want || 'none'}`);
			}
			expect(wrong).toEqual([]);
		});
	}
});
