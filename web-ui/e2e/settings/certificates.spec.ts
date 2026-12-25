/**
 * Settings › Certificates against a seeded server (.github/test-stack/up.sh),
 * as its owner: the self-signed certificate of a new server, the host
 * name, Let's Encrypt refused while the server answers no challenge, an
 * upload with a refused key and one that works, a new self-signed
 * certificate, and the page closed to a manager. The tests share the
 * server's certificate, so they run in order. The upload makes its
 * certificates with openssl and skips without it.
 *
 *   NEOPBX_URL=http://127.0.0.1:<port> E2E_SECRETS_DIR=<secrets> npx playwright test settings/certificates
 */
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type { Page } from '@playwright/test';
import { test, expect, expectNoAxeViolations } from '../fixtures.ts';
import {
	answerStepUps,
	askForPassword,
	confirm,
	dialog,
	nextRequest,
	open,
	stepUp,
	stepUpIfAsked
} from '../people/actions.ts';
import { e2ePassword } from '../roles.ts';
import { openMore } from './actions.ts';

test.skip(process.env.NEOPBX_FIXTURES === '1', 'needs a real server');
test.describe.configure({ mode: 'serial' });

const HOST = 'pbx.fernhill.example';

/** The step-up's first refusal and the refusals the tests ask for are no failures */
test.use({
	allowProblems:
		/http 4(03|09|22): (PATCH|POST) .*\/api\/certificates|status of 4(03|09|22)|http 403: POST .*\/auth\/step-up/
});

async function openTab(page: Page) {
	await open(page, '/settings?tab=certificates', 'Settings');
	await expect(page.getByRole('heading', { name: 'Certificate in use' })).toBeVisible();
}

/** The facts of the certificate in use */
const inUse = (page: Page) => page.locator('dl[aria-label="Certificate in use"]');

/** Saves the form, with the step-up when the server asks for it */
async function save(page: Page) {
	await page.getByRole('button', { name: 'Save changes' }).click();
	await stepUpIfAsked(page, page.getByText(/^(Saved|Not saved): /));
}

function hasOpenssl(): boolean {
	try {
		execFileSync('openssl', ['version'], { stdio: 'ignore' });
		return true;
	} catch {
		return false;
	}
}

/** A test authority and a certificate it signs for the host, with its key, in a new folder */
function makeCertificate(): { dir: string; chain: string; key: string; otherKey: string } {
	const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-e2e-cert-'));
	const run = (...args: string[]) => execFileSync('openssl', args, { cwd: dir, stdio: 'ignore' });
	const ec = ['-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:P-256', '-nodes'];
	run(
		'req',
		'-x509',
		...ec,
		'-keyout',
		'ca.key',
		'-out',
		'ca.pem',
		'-days',
		'30',
		'-subj',
		'/O=Fernhill IT/CN=Fernhill IT Test CA',
		'-addext',
		'basicConstraints=critical,CA:TRUE',
		'-addext',
		'keyUsage=critical,keyCertSign'
	);
	run('req', ...ec, '-keyout', 'leaf.key', '-out', 'leaf.csr', '-subj', `/CN=${HOST}`);
	fs.writeFileSync(
		path.join(dir, 'ext.cnf'),
		`subjectAltName=DNS:${HOST}\nextendedKeyUsage=serverAuth\nkeyUsage=critical,digitalSignature\nbasicConstraints=CA:FALSE\n`
	);
	run(
		'x509',
		'-req',
		'-in',
		'leaf.csr',
		'-CA',
		'ca.pem',
		'-CAkey',
		'ca.key',
		'-CAcreateserial',
		'-out',
		'leaf.pem',
		'-days',
		'90',
		'-extfile',
		'ext.cnf'
	);
	run('req', ...ec, '-keyout', 'other.key', '-out', 'other.csr', '-subj', '/CN=other');
	fs.writeFileSync(
		path.join(dir, 'chain.pem'),
		fs.readFileSync(path.join(dir, 'leaf.pem'), 'utf8') + fs.readFileSync(path.join(dir, 'ca.pem'), 'utf8')
	);
	return {
		dir,
		chain: path.join(dir, 'chain.pem'),
		key: path.join(dir, 'leaf.key'),
		otherKey: path.join(dir, 'other.key')
	};
}

test('shows the certificate in use with its state, in light and dark, and axe finds nothing', async ({
	page
}) => {
	await openTab(page);
	await expect(inUse(page).getByText('SHA-256 fingerprint')).toBeVisible();
	await expect(page.getByRole('radiogroup', { name: 'Certificate source' })).toBeVisible();
	await openMore(page, 'More certificate settings');
	await expect(page.getByText(/HTTPS is off on this server/)).toBeVisible();
	await expectNoAxeViolations(page);
	await page.emulateMedia({ colorScheme: 'dark' });
	await expectNoAxeViolations(page);
});

test('saves the host name after a step-up, and the self-signed certificate names it', async ({ page }) => {
	await openTab(page);
	await page.getByRole('radio', { name: /Self-signed/ }).check();
	await page.getByLabel('Public host name').fill(HOST);
	// A new server has neither; a second run of the suite finds both set
	if (await page.getByText(/unsaved change/).isVisible()) {
		await save(page);
		await expect(page.getByText(/^Saved: /)).toBeVisible();
	}
	await expect(inUse(page)).toContainText(HOST);
	await expect(page.locator('.status', { hasText: 'Self-signed' })).toBeVisible();
});

test("Let's Encrypt is refused while the server answers no challenge, and the page says why", async ({
	page
}) => {
	await openTab(page);
	await page.getByRole('radio', { name: /Let's Encrypt/ }).check();
	await expect(page.getByText(/This server answers no challenge because HTTPS is off/)).toBeVisible();
	await expect(page.getByRole('button', { name: 'Order certificate' })).toBeDisabled();
	await save(page);
	await expect(page.getByText(/Not saved: The server cannot answer an ACME challenge/)).toBeVisible();
	await page.getByRole('button', { name: 'Discard' }).click();
	await expect(page.getByRole('radio', { name: /Self-signed/ })).toBeChecked();
});

test('an upload with a key of another certificate is refused in the dialog; the right one is used', async ({
	page
}) => {
	test.skip(!hasOpenssl(), 'openssl makes the test certificates');
	const pki = makeCertificate();
	try {
		await openTab(page);
		await page.getByRole('radio', { name: /Uploaded/ }).check();
		await page.getByRole('button', { name: 'Upload certificate…' }).click();
		const d = dialog(page, 'Upload a certificate');
		await d.getByLabel(/^Certificate/).setInputFiles(pki.chain);
		await d.getByLabel('Private key').setInputFiles(pki.otherKey);
		// The question for the password sits on the dialog, which is as it was after a
		// Cancel, and shows the refusal after the password (#2994)
		const question = dialog(page, 'Confirm it is you');
		await askForPassword(page, '**/api/certificates/upload', 2);
		await d.getByRole('button', { name: 'Upload' }).click();
		await question.getByRole('button', { name: 'Cancel' }).click();
		await expect(question).toBeHidden();
		await expect(d.getByLabel(/^Certificate/)).toHaveValue(/chain\.pem$/);
		await d.getByRole('button', { name: 'Upload' }).click();
		await stepUp(page, e2ePassword());
		await expect(d.getByText('The private key does not belong to the certificate.')).toBeVisible();
		await expect(d.getByLabel(/^Certificate/)).toHaveValue(/chain\.pem$/);
		await answerStepUps(page);

		await d.getByLabel('Private key').setInputFiles(pki.key);
		const sent = nextRequest(page, 'POST', /^\/api\/certificates\/upload$/);
		await d.getByRole('button', { name: 'Upload' }).click();
		const body = (await sent).postDataJSON() as Record<string, string>;
		expect(body.certificate_pem).toContain('BEGIN CERTIFICATE');
		await expect(d).toBeHidden();
		await expect(page.getByText('The certificate is uploaded and in use.')).toBeVisible();
		await expect(inUse(page)).toContainText('CN=Fernhill IT Test CA,O=Fernhill IT');
		await expect(page.locator('.status', { hasText: 'Not trusted' })).toBeVisible();
		await expect(page.locator('body')).not.toContainText('PRIVATE KEY');
	} finally {
		fs.rmSync(pki.dir, { recursive: true, force: true });
	}
});

test('a new self-signed certificate after a question', async ({ page }) => {
	await openTab(page);
	await page.getByRole('radio', { name: /Self-signed/ }).check();
	if (await page.getByText(/unsaved change/).isVisible()) await save(page);
	await expect(page.locator('.status', { hasText: 'Self-signed' })).toBeVisible();
	const before = await inUse(page).locator('.mono').textContent();
	await page.getByRole('button', { name: 'Make a new one…' }).click();
	const sent = nextRequest(page, 'POST', /^\/api\/certificates\/self-signed$/);
	await confirm(page, 'Make a new self-signed certificate?', 'Make a new one');
	const made = page.getByText('A new self-signed certificate is in use.');
	await stepUpIfAsked(page, made);
	await sent;
	await expect(made).toBeVisible();
	await expect(inUse(page).locator('.mono')).not.toHaveText(before ?? '');
});

test.describe('a manager', () => {
	test.use({ role: 'manager' });

	test('cannot open the certificates', async ({ page }) => {
		await page.goto('/settings?tab=certificates');
		await expect(
			page.getByRole('heading', { level: 1, name: "You don't have access to this page" })
		).toBeVisible();
	});
});
