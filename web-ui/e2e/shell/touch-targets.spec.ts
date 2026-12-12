/**
 * On a touch screen every row name and every tab is a 44 px target
 * (web-ui/README.md): a table row's name with a second line under it
 * (#488), and a tab with a short label (#561).
 */
import { test, expect } from '../fixtures.ts';
import { UI } from '../roles.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

test("a row's name is 44 px high on touch, with one line or two (#488)", async ({ page }) => {
	await page.goto(`${UI}/phone/voicemail/manage`);
	// Lena Brandt has her number on a second line, Unknown caller has one line
	const names = page.getByRole('table').getByRole('button', { name: /^(Lena Brandt|Unknown caller)/ });
	await expect(names).toHaveCount(2);
	for (const box of await names.evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height)))
		expect(box).toBeGreaterThanOrEqual(44);
});

test('a tab with a short label is 44 px wide on touch (#561)', async ({ page }) => {
	// The fax page's "Boxes" tab that was narrower than 44 px by its label alone is gone (#1548):
	// the reports page's tabs follow the same rule
	await page.goto(`${UI}/supervisor/reports`);
	const tab = page.getByRole('tab', { name: 'Reports', exact: true });
	await expect(tab).toBeVisible();
	const box = await tab.boundingBox();
	expect(box?.width).toBeGreaterThanOrEqual(44);
	expect(box?.height).toBeGreaterThanOrEqual(44);
});
