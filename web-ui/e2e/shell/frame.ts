/**
 * The console's frame as a person or a screen reader finds it (the kit's
 * Rail and AreaNav): the far-left rail is the navigation named "Areas", and
 * an area's entry list is the navigation named after the area. The rail
 * starts with the logo, a link home named after the product, then the area
 * links, Help and the account menu.
 */
import type { Locator, Page } from '@playwright/test';

export const areaRail = (page: Page): Locator => page.getByRole('navigation', { name: 'Areas', exact: true });

/**
 * The words of the area links, in the rail and in the bar at the bottom of a phone: an icon's name is
 * text too, so the whole link has more than its word
 */
export const areaWords = (rail: Locator): Locator =>
	rail.getByRole('link').locator('.rail-label, .bottom-rail-btn > span:last-child');

export const entryList = (page: Page, area: string): Locator =>
	page.getByRole('navigation', { name: area, exact: true });

/** The console has drawn: an entry list, or the web caller */
export const consoleDrawn = (page: Page): Locator =>
	page
		.getByRole('navigation', { name: /^(Admin|Supervisor|Phone)$/ })
		.or(page.locator('.np-app'))
		.first();
