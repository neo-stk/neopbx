import { describe, expect, test } from 'vitest';
import type { EmergencyPlace } from '../../../src/lib/api/callrules.ts';
import {
	NO_LOCATION,
	addressOk,
	addressText,
	incompleteInUS,
	mailLines,
	wrongMail
} from '../../../src/lib/callrules/places.ts';

const office = {
	...NO_LOCATION,
	house_number: '350',
	street: 'Fifth Avenue',
	city: 'New York',
	state: 'NY',
	postal_code: '10118',
	country: 'US',
	floor: '3'
};
const place = (id: string, over: Partial<EmergencyPlace> = {}): EmergencyPlace => ({
	id,
	name: id,
	location: office,
	people: [],
	addresses: ['desk@fernhill.example'],
	...over
});

describe('the address of a place', () => {
	test('reads as one line', () => {
		expect(addressText(office)).toBe('350 Fifth Avenue, New York, NY 10118');
		expect(addressText({ ...NO_LOCATION, room: '7' })).toBe('');
	});

	test('is whole, or not there at all', () => {
		expect(addressOk(office)).toBe(true);
		expect(addressOk({ ...NO_LOCATION, country: 'US', floor: '3' })).toBe(true);
		expect(addressOk({ ...office, city: ' ' })).toBe(false);
		expect(addressOk({ ...office, postal_code: '101' })).toBe(false);
		expect(addressOk({ ...office, country: 'DE', state: '', postal_code: '10117' })).toBe(true);
		expect(addressOk({ ...NO_LOCATION, city: 'New York' })).toBe(false);
	});
});

test('mail addresses come one per line, and the first wrong one is named', () => {
	expect(mailLines(' a@x.example \n\nb@x.example, c')).toEqual(['a@x.example', 'b@x.example', 'c']);
	expect(wrongMail(['a@x.example', 'c'])).toBe('c');
	expect(wrongMail(['a@x.example'])).toBe('');
});

test('a place in the United States needs an address and somebody who is told', () => {
	const sites = [{ site_id: '2', country: 'DE' }] as never;
	const list = [
		place('main'),
		place('1', { addresses: [] }),
		place('2', { addresses: [], location: NO_LOCATION }),
		place('3', { location: NO_LOCATION })
	];
	expect(incompleteInUS(list, { country: 'US', sites }).map((p) => p.id)).toEqual(['1', '3']);
	expect(incompleteInUS(list, { country: 'GB', sites })).toEqual([]);
});
