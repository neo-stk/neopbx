import { test, expect } from './fixtures.ts';

const logo = 'https://pbx.example/branding/logo-dark?v=0123456789ab';

test.use({
	role: 'anonymous',
	allowProblems: /^http 404: GET https:\/\/pbx\.example\/branding\/logo-dark\?v=0123456789ab$/
});

test('an allowed missing image does not fail again through the browser console', async ({
	page,
	problems
}) => {
	await page.route(logo, (route) => route.fulfill({ status: 404, body: 'gone' }));
	const logged = page.waitForEvent('console', (message) => message.type() === 'error');
	await page.setContent(`<img alt="Logo" src="${logo}">`);
	expect((await logged).location().url).toBe(logo);
	expect(problems.list).toContain(`http 404: GET ${logo}`);
});
