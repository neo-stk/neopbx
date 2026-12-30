import type { Locator } from '@playwright/test';

/** The options of a field that searches a list on the server (the kit's Combobox), while it is open */
export const optionsOf = (field: Locator): Locator => field.locator('xpath=..').getByRole('option');

/** Picks an option there: finds it by the number in its name, as people do, or takes the one in a place */
export async function pickFrom(field: Locator, which: string | number): Promise<void> {
	await field.click();
	if (typeof which === 'number') return optionsOf(field).nth(which).click();
	const number = /\d{3,}/.exec(which)?.[0];
	if (number) await field.fill(number);
	await optionsOf(field).filter({ hasText: which }).first().click();
}
