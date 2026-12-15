/**
 * Print to fax with the installed app on Windows and macOS, as a customer
 * gets it: the unsigned installer's app with the fake phone system of
 * fake-pbx.ts (no test stack runs there), the printer put into the system,
 * a real print from a system program (Out-Printer on Windows, lp on macOS),
 * the fake system's page driven over Chromium's remote debugging port (the
 * packaged app's fuses keep Node's inspector off, so Playwright's Electron
 * launcher cannot attach), and the fax checked where the fake system
 * received it. No test stack runs there, so the fake system's page stands
 * in for the web caller's sender (fake-pbx.ts): it takes the printouts
 * through the app's bridge exactly as the web caller does, which the
 * Linux test (fax-printer.spec.ts) drives against the real one.
 * Then a second account of the computer tries to print through the first
 * one's printer, signing out takes the printer away, and on Windows
 * uninstalling does too.
 *
 *   FAX_INSTALLED_APP=<the app's executable> npx playwright test e2e/fax-installed.spec.ts
 */
import { chromium, expect, test, type Browser, type Page } from '@playwright/test';
import { execFileSync, spawn, spawnSync, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { startFakePbx } from './fake-pbx.ts';
import { testPdf } from './fax-docs.ts';

const exe = process.env.FAX_INSTALLED_APP ?? '';
const win = process.platform === 'win32';
test.skip(!exe || (process.platform !== 'win32' && process.platform !== 'darwin'), 'needs FAX_INSTALLED_APP on Windows or macOS');
// One app instance for the whole run: a retry could not attach to it again
test.describe.configure({ mode: 'serial', retries: 0 });

const DEBUG_PORT = 9339;
const work = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-fax-installed-'));
const shots = process.env.FAX_SHOTS_DIR ?? '';

let child: ChildProcess;
let browser: Browser;
let fake: Awaited<ReturnType<typeof startFakePbx>>;

/** Runs a PowerShell script whole (read from standard input PowerShell runs it line by line). */
const ps = (script: string) =>
	execFileSync(
		'powershell.exe',
		['-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-EncodedCommand', Buffer.from(script, 'utf16le').toString('base64')],
		{ encoding: 'utf8' }
	);

/** The NeoPBX fax printers the system has: names on Windows, CUPS's device lines on macOS. */
function printers(): string {
	try {
		return win
			? ps("Get-Printer | Where-Object { $_.Name -like 'NeoPBX Fax*' } | ForEach-Object { $_.Name + ' | ' + $_.PortName }")
			: execFileSync('lpstat', ['-v'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] });
	} catch {
		return '';
	}
}
/** The printer program's queue on macOS, from its state in the app's data. */
function ourQueue(): string {
	try {
		return (JSON.parse(fs.readFileSync(path.join(userData(), 'fax-printer', 'state.json'), 'utf8')) as { queue?: string }).queue ?? '';
	} catch {
		return '';
	}
}
const hasPrinter = () => (win ? printers().split(/\r?\n/).some((l) => l.startsWith('NeoPBX Fax | ')) : !!ourQueue() && printers().includes(`device for ${ourQueue()}:`));

function userData(): string {
	return win ? path.join(process.env.APPDATA!, 'NeoPBX') : path.join(os.homedir(), 'Library', 'Application Support', 'NeoPBX');
}
/** Windows: the printer's spool folder, in the local AppData (P140). */
const ownSpool = () => path.join(process.env.LOCALAPPDATA!, 'NeoPBX', 'fax-printer', 'spool');
/** Windows: where the printer wrote before P140, in the roaming AppData. */
const oldSpool = () => path.join(userData(), 'fax-printer', 'spool');

/**
 * Windows: an account's printer as a build from before P140 set it up,
 * writing into the roaming AppData (port), with the account's rights as the
 * program gives them. sid '' is the runner's own account.
 */
function oldPrinter(name: string, port: string, sid = '', descriptor: 'before' | 'account' = 'before'): void {
	ps(
		[
			"$ErrorActionPreference = 'Stop'",
			sid ? `$sid = '${sid}'` : '$sid = ([System.Security.Principal.WindowsIdentity]::GetCurrent()).User.Value',
			`Add-PrinterPort -Name '${port}'`,
			...(descriptor === 'before'
				? [
						"$sddl = 'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;' + $sid + ')(A;CIIO;GX;;;' + $sid + ')(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)'",
						`Add-Printer -Name '${name}' -DriverName 'Microsoft Print To PDF' -PortName '${port}'`,
						`Set-Printer -Name '${name}' -PermissionSDDL $sddl`
					]
				: [
						// The account's descriptor of P146a, which leaves administrators no right to change the printer
						"$sddl = 'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;' + $sid + ')(A;CIIO;GX;;;' + $sid + ')(A;OIIO;RPWPSDRC;;;' + $sid + ')(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)'",
						`Add-Printer -Name '${name}' -DriverName 'Microsoft Print To PDF' -PortName '${port}' -PermissionSDDL $sddl`
					])
		].join('\n')
	);
}
/**
 * Windows: sets a printer's access list by its name, which the administrators' rights to change the
 * descriptor allow where Set-Printer is refused (the account's descriptor of P146a).
 */
function setPrinterAccess(name: string, sddl: string): void {
	ps(
		[
			"$ErrorActionPreference = 'Stop'",
			"Add-Type -TypeDefinition @'",
			'using System;',
			'using System.ComponentModel;',
			'using System.Runtime.InteropServices;',
			'public static class E2ePrinterAccess {',
			'  [DllImport("advapi32.dll", CharSet = CharSet.Unicode)] static extern uint SetNamedSecurityInfo(string name, int type, int info, IntPtr owner, IntPtr group, IntPtr dacl, IntPtr sacl);',
			'  [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool ConvertStringSecurityDescriptorToSecurityDescriptor(string text, int revision, out IntPtr sd, out int length);',
			'  [DllImport("advapi32.dll", SetLastError = true)] static extern bool GetSecurityDescriptorDacl(IntPtr sd, out bool present, out IntPtr dacl, out bool defaulted);',
			'  public static void Set(string name, string sddl) {',
			'    IntPtr sd, dacl; int length; bool present, defaulted;',
			'    if (!ConvertStringSecurityDescriptorToSecurityDescriptor(sddl, 1, out sd, out length)) throw new Win32Exception();',
			'    if (!GetSecurityDescriptorDacl(sd, out present, out dacl, out defaulted) || !present) throw new Win32Exception();',
			'    uint r = SetNamedSecurityInfo(name, 3, 4, IntPtr.Zero, IntPtr.Zero, dacl, IntPtr.Zero);',
			'    if (r != 0) throw new Win32Exception((int)r);',
			'  }',
			'}',
			"'@",
			`[E2ePrinterAccess]::Set('${name.replace(/'/g, "''")}', '${sddl}')`
		].join('\n')
	);
}
/** Windows: removes a test account's printers, whose descriptor (P146a) leaves the administrators no right to remove them until they take it. */
function removeTestPrinters(like: string): void {
	const names = ps(`Get-Printer | Where-Object { $_.Name -like '${like}' } | ForEach-Object { $_.Name }`).split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
	for (const name of names) {
		try {
			setPrinterAccess(name, 'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;;LCSWSDRCWDWO;;;BA)');
		} catch (e) {
			console.log(`taking the rights on ${name}: ${e}`);
		}
		ps(`Remove-Printer -Name '${name.replace(/'/g, "''")}'`);
	}
}
/** Windows: prints a page to a printer as this (elevated) administrator: "printed", or "refused: <why>". */
function adminPrint(name: string): string {
	return ps(`try { 'Page of an administrator' | Out-Printer -Name '${name.replace(/'/g, "''")}' -ErrorAction Stop; 'printed' } catch { 'refused: ' + $_.Exception.Message }`).trim();
}
/** Windows: pauses or resumes a printer's whole queue, as an administrator. */
function pausePrinter(name: string, pause: boolean): void {
	ps(`Invoke-CimMethod -InputObject (Get-CimInstance Win32_Printer -Filter "Name='${name.replace(/'/g, "''")}'") -MethodName ${pause ? 'Pause' : 'Resume'} | Out-Null`);
}
const jobsIn = (name: string) => Number(ps(`@(Get-PrintJob -PrinterName '${name.replace(/'/g, "''")}' -ErrorAction SilentlyContinue).Count`).trim());

async function launch(): Promise<void> {
	child = spawn(exe, [`--remote-debugging-port=${DEBUG_PORT}`, '--lang=en-US'], { stdio: 'ignore', detached: false, env: { ...process.env, LANG: 'en_US.UTF-8' } });
	await expect
		.poll(async () => fetch(`http://127.0.0.1:${DEBUG_PORT}/json/version`).then((r) => r.ok).catch(() => false), { timeout: 60_000 })
		.toBe(true);
	browser = await chromium.connectOverCDP(`http://127.0.0.1:${DEBUG_PORT}`);
}

const pages = (): Page[] => browser.contexts().flatMap((c) => c.pages());

/** The fake system's page, where the printouts go */
async function systemPage(): Promise<Page> {
	const find = () => pages().find((p) => !p.isClosed() && p.url().startsWith(fake.url));
	await expect.poll(() => !!find(), { timeout: 120_000 }).toBe(true);
	return find()!;
}

/** The page's sender, open with a printout */
async function sender(timeout = 120_000): Promise<Page> {
	const w = await systemPage();
	await expect(w.getByRole('dialog', { name: 'New fax' })).toBeVisible({ timeout });
	return w;
}

/** Whether the page's sender is open */
const senderOpen = async () => (await systemPage()).getByRole('dialog', { name: 'New fax' }).isVisible();

/**
 * Printouts that come right after the printer program started are ones the
 * print system kept while it was away (fax-handoff.ts): they are offered,
 * not opened. A test of a printout made now starts after that.
 */
let quietAt = 0;
async function afterBacklog(): Promise<void> {
	const wait = quietAt - Date.now();
	if (wait > 0) await new Promise((r) => setTimeout(r, wait));
}

/** Reloads the fake system's window: the app looks again whether the person may send faxes. */
async function reloadSystem(): Promise<void> {
	const p = pages().find((x) => x.url().startsWith(fake.url));
	await p?.reload();
}

test.beforeAll(async () => {
	fake = await startFakePbx();
	fs.mkdirSync(userData(), { recursive: true });
	fs.writeFileSync(
		path.join(userData(), 'settings.json'),
		JSON.stringify({
			version: 2,
			sealed: false,
			systems: [{ id: 'sys-fake', name: 'Fernhill IT', origin: fake.url, partition: 'persist:neopbx-system-sys-fake' }],
			activeSystemId: 'sys-fake',
			defaultLinkSystemId: '',
			launchAtLogin: false,
			protocols: false,
			confirmLinks: true,
			hotkeys: { dial: '', answer: '', hangup: '' },
			callPage: '',
			callPageTrigger: 'ringing',
			windowBounds: {}
		})
	);
	fs.writeFileSync(path.join(work, 'offer.pdf'), testPdf(2));
	fs.writeFileSync(path.join(work, 'offer.txt'), ['Fernhill IT', '', 'Offer for Hotel am See', '', ...Array.from({ length: 40 }, (_, i) => `Line ${i + 1}`)].join('\r\n'));
	if (win) {
		// A printout left waiting in its folder, and a job held in its paused queue
		const old = path.join(oldSpool(), 'printout.pdf');
		fs.mkdirSync(oldSpool(), { recursive: true });
		fs.writeFileSync(old, testPdf(1));
		oldPrinter('NeoPBX Fax', old);
		pausePrinter('NeoPBX Fax', true);
		ps(`'Printed before the update' | Out-Printer -Name 'NeoPBX Fax'`);
		expect(jobsIn('NeoPBX Fax')).toBe(1);
	}
	await launch();
});

test('Windows: an administrator\'s app points the printer from before at the local AppData, with its queue', async () => {
	test.skip(!win, 'the spool folder is Windows only');
	test.setTimeout(420_000);
	const old = path.join(oldSpool(), 'printout.pdf');
	// The runner's account administers without a prompt: the first start already moves the printer
	await expect.poll(printers, { timeout: 120_000 }).toContain(path.join(ownSpool(), 'printout.pdf'));
	console.log(printers());
	expect(printers()).not.toContain(old);
	expect(printers().split('\n').filter((l) => l.startsWith('NeoPBX Fax'))).toHaveLength(1);
	// The same printer, not a new one: the job held in its queue is still there
	expect(jobsIn('NeoPBX Fax')).toBe(1);
	// The printout waiting in the old folder came along and is offered first
	const w = await systemPage();
	await expect(w.getByText(/^1 printout waiting since /)).toBeVisible({ timeout: 180_000 });
	expect(fs.existsSync(oldSpool())).toBe(false);
	await w.getByRole('button', { name: 'Discard' }).click();
	await expect(w.locator('#offer')).toBeHidden();
	// The held job prints into the local folder once the queue goes on
	pausePrinter('NeoPBX Fax', false);
	await expect(w.getByText(/^1 printout waiting since /)).toBeVisible({ timeout: 180_000 });
	await w.getByRole('button', { name: 'Discard' }).click();
	await expect(w.locator('#offer')).toBeHidden();
	expect(jobsIn('NeoPBX Fax')).toBe(0);
	// The step removes the old port once no printer uses it; where the spooler still held it, the next
	// elevated step does, so it is logged here and not required
	console.log(ps(`if (Get-PrinterPort -Name '${old}' -ErrorAction SilentlyContinue) { 'old port: stayed' } else { 'old port: gone' }`).trim());
	expect(printers()).not.toContain(old);
});

test.afterAll(async () => {
	await browser?.close().catch(() => undefined);
	child?.kill();
	fake?.server.close();
});

test('the installed app puts NeoPBX Fax into the system, with no driver to install', async () => {
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
	// The printer program runs from here on
	quietAt = Date.now() + 47_000;
	const list = printers();
	console.log(list);
	// The secret is not on show: Windows keeps it in the port of an account-only printer, CUPS hides the password
	if (!win) expect(list).not.toContain('fax:');
});

/** The whole screen as a PNG, for the pull request's pictures; never fails the test. */
function screen(file: string): void {
	try {
		if (win)
			ps(
				[
					'Add-Type -AssemblyName System.Windows.Forms, System.Drawing',
					'$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds',
					'$img = New-Object System.Drawing.Bitmap $b.Width, $b.Height',
					'$g = [System.Drawing.Graphics]::FromImage($img)',
					'$g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)',
					`$img.Save('${file}', [System.Drawing.Imaging.ImageFormat]::Png)`
				].join('\n')
			);
		else execFileSync('screencapture', ['-x', file]);
	} catch (e) {
		console.log(`no screenshot: ${String(e).slice(0, 200)}`);
	}
}

/** The printer in the system's own list of printers, light and dark where the runner lets the theme change. */
async function printerShots(): Promise<void> {
	if (!shots) return;
	for (const dark of [false, true]) {
		try {
			if (win) {
				const v = dark ? 0 : 1;
				ps(`$k = 'HKCU:\\Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize'; Set-ItemProperty $k AppsUseLightTheme ${v}; Set-ItemProperty $k SystemUsesLightTheme ${v}`);
				spawn('explorer.exe', ['shell:::{A8A91A66-3A7D-4424-8D24-04E180695C7A}'], { stdio: 'ignore' });
			} else {
				execFileSync('osascript', ['-e', `tell application "System Events" to tell appearance preferences to set dark mode to ${dark}`], { stdio: 'ignore' });
				execFileSync('open', ['x-apple.systempreferences:com.apple.Print-Scan-Settings.extension']);
			}
		} catch (e) {
			console.log(`no theme or printer list: ${String(e).slice(0, 200)}`);
		}
		await new Promise((r) => setTimeout(r, 6000));
		screen(path.join(shots, `printers-${process.platform}-${dark ? 'dark' : 'light'}.png`));
	}
	try {
		if (win) ps("$k = 'HKCU:\\Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize'; Set-ItemProperty $k AppsUseLightTheme 1; Set-ItemProperty $k SystemUsesLightTheme 1");
		else execFileSync('osascript', ['-e', 'tell application "System Events" to tell appearance preferences to set dark mode to false'], { stdio: 'ignore' });
	} catch {
		/* the theme stays */
	}
}

test("a print from a system program opens the sender of the signed-in system's page, and the fax reaches the phone system", async () => {
	await printerShots();
	await afterBacklog();
	if (win) {
		// PowerShell's Out-Printer prints through Windows' spooler and its IPP class driver, as any program does
		const name = printers().split('\n').find((l) => l.startsWith('NeoPBX Fax'))!.split(' | ')[0]!.trim();
		ps(`Get-Content -Raw ${JSON.stringify(path.join(work, 'offer.txt')).replace(/"/g, "'")} | Out-Printer -Name '${name}'`);
	} else execFileSync('lp', ['-d', ourQueue(), '-o', 'media=A4', path.join(work, 'offer.pdf')]);
	const w = await sender();
	await expect(w.locator('#files li')).toHaveCount(1);
	await w.getByLabel('To').fill('+49 30 23125 941');
	await w.getByRole('button', { name: /^Send \d+ pages?$/ }).click();
	await expect.poll(() => fake.faxes.length, { timeout: 60_000 }).toBe(1);
	await expect(w.getByRole('dialog', { name: 'New fax' })).toBeHidden();
	const fax = fake.faxes[0]!;
	expect(fax.number).toBe('+493023125941');
	expect(fax.pages.length).toBeGreaterThan(0);
	for (const p of fax.pages) {
		expect(p.width).toBe(1728);
		expect(p.xres).toBe(204);
		expect(p.yres).toBe(196);
		// A page of a printed document: as tall as A4 or Letter at 196 lines an inch
		expect(p.height).toBeGreaterThan(2050);
		expect(p.height).toBeLessThan(2300);
	}
	if (!win) {
		// The PDF's bars came through: 30 and 60 mm, give or take the printable area's scale
		expect(fax.pages).toHaveLength(2);
		expect(Math.max(...fax.pages[0]!.bars)).toBeGreaterThan(150);
	}
});

test("another account of the computer cannot print through this account's printer", async () => {
	const before = fake.faxes.length;
	if (win) {
		const pw = `Fx-${Math.random().toString(36).slice(2, 10)}-9a!`;
		const out = path.join('C:\\Users\\Public', 'neopbx-faxbob.txt');
		fs.rmSync(out, { force: true });
		const script = path.join('C:\\Users\\Public', 'neopbx-faxbob.ps1');
		const name = printers().split('\n').find((l) => l.startsWith('NeoPBX Fax'))!.split(' | ')[0]!.trim();
		fs.writeFileSync(
			script,
			[
				`$out = '${out}'`,
				"'whoami: ' + (whoami) | Out-File $out",
				`try { 'Fernhill test page' | Out-Printer -Name '${name}' -ErrorAction Stop; 'print: done' | Out-File $out -Append } catch { 'print: refused ' + $_.Exception.Message | Out-File $out -Append }`,
				`try { (Get-Printer -Name '${name}' -ErrorAction Stop).PortName | ForEach-Object { 'port: ' + $_ } | Out-File $out -Append } catch { 'port: hidden ' + $_.Exception.Message | Out-File $out -Append }`
			].join('\r\n')
		);
		ps(
			[
				`New-LocalUser -Name faxbob -Password (ConvertTo-SecureString '${pw}' -AsPlainText -Force) -PasswordNeverExpires | Out-Null`,
				// A standard account still; on Windows Server only this group may run a task without being signed in
				"Add-LocalGroupMember -Group 'Performance Log Users' -Member faxbob",
				`schtasks /create /tn neopbx-faxbob /tr "powershell -NoProfile -ExecutionPolicy Bypass -File ${script}" /sc once /st 23:59 /ru faxbob /rp '${pw}' /f | Out-Null`,
				'schtasks /run /tn neopbx-faxbob | Out-Null'
			].join('\n')
		);
		await expect.poll(() => (fs.existsSync(out) ? fs.readFileSync(out, 'utf16le') : ''), { timeout: 120_000 }).toMatch(/print: /);
		const said = fs.readFileSync(out, 'utf16le');
		console.log(said);
		expect(said).toMatch(/whoami: .*faxbob/i);
		expect(said).toMatch(/print: refused/);
		ps('schtasks /delete /tn neopbx-faxbob /f | Out-Null; Remove-LocalUser -Name faxbob');
	} else {
		const pw = `Fx-${Math.random().toString(36).slice(2, 10)}-9a`;
		execFileSync('sudo', ['sysadminctl', '-addUser', 'faxbob', '-password', pw], { stdio: 'ignore' });
		// A document the other account may read: the refusal must come from the printer, not from the file
		const shared = '/Users/Shared/neopbx-fax-offer.pdf';
		fs.copyFileSync(path.join(work, 'offer.pdf'), shared);
		fs.chmodSync(shared, 0o644);
		let said = '';
		try {
			said = execFileSync('sudo', ['-u', 'faxbob', 'lp', '-d', ourQueue(), '/Users/Shared/neopbx-fax-offer.pdf'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
		} catch (e) {
			said = `refused: ${String((e as { stderr?: string }).stderr ?? e)}`;
		}
		console.log(said);
		expect(said).toMatch(/refused: .*(Not allowed|Forbidden|not authorized)/i);
		// Claiming to be this account (lp -U) is refused too: cupsd checks who is on the socket
		try {
			said = execFileSync('sudo', ['-u', 'faxbob', 'lp', '-U', os.userInfo().username, '-d', ourQueue(), shared], {
				encoding: 'utf8',
				stdio: ['ignore', 'pipe', 'pipe'],
				timeout: 60_000
			});
		} catch (e) {
			said = `refused: ${String((e as { stderr?: string }).stderr ?? e)}`;
		}
		console.log(said);
		expect(said).toMatch(/refused: .*(Unauthorized|Not allowed|Forbidden|not authorized)/i);
		execFileSync('sudo', ['sysadminctl', '-deleteUser', 'faxbob'], { stdio: 'ignore' });
	}
	// Nothing came through: no sender and no fax
	await new Promise((r) => setTimeout(r, 15_000));
	expect(await senderOpen()).toBe(false);
	expect(fake.faxes.length).toBe(before);
});

/** Prints a text file with a system program: Out-Printer on Windows, lp on macOS. */
function printText(file: string): void {
	if (win) {
		// This account's printer: the one writing into its folder (another account's may be there too)
		const own = path.join(ownSpool(), 'printout.pdf');
		const name = printers().split('\n').find((l) => l.includes(own))!.split(' | ')[0]!.trim();
		ps(`Get-Content -Raw '${file}' | Out-Printer -Name '${name}'`);
	} else execFileSync('lp', ['-d', ourQueue(), file]);
}

test("Windows: a print of the system on the account's printer is taken out and said, never offered", async () => {
	test.skip(!win, 'Windows only');
	test.setTimeout(300_000);
	const log = path.join(userData(), 'logs', 'desktop.log');
	const before = fs.existsSync(log) ? fs.statSync(log).size : 0;
	const said = () => (fs.existsSync(log) ? fs.readFileSync(log).subarray(before).toString('utf8') : '');
	// A service prints: SYSTEM keeps the print right, which Windows needs for the printer to exist (P146a)
	const script = path.join('C:\\Users\\Public', 'neopbx-system-print.ps1');
	fs.writeFileSync(script, "'Printed by a service' | Out-Printer -Name 'NeoPBX Fax'\r\n");
	ps(
		[
			`schtasks /create /tn neopbx-system-print /tr "powershell -NoProfile -ExecutionPolicy Bypass -File ${script}" /sc once /st 23:59 /ru SYSTEM /f | Out-Null`,
			'schtasks /run /tn neopbx-system-print | Out-Null'
		].join('\n')
	);
	try {
		await expect.poll(() => said().includes('fax.event refused foreign'), { timeout: 120_000 }).toBe(true);
		await expect.poll(() => jobsIn('NeoPBX Fax'), { timeout: 60_000 }).toBe(0);
		expect(said()).not.toContain('took the printout');
		expect(await senderOpen()).toBe(false);
	} finally {
		ps('schtasks /delete /tn neopbx-system-print /f | Out-Null');
	}
});

test('Windows: a print of the system that lands in the spool folder is deleted and said once, never a printout', async () => {
	test.skip(!win, 'Windows only');
	test.setTimeout(360_000);
	const log = path.join(userData(), 'logs', 'desktop.log');
	const own = path.join(ownSpool(), 'printout.pdf');
	const script = path.join('C:\\Users\\Public', 'neopbx-system-print.ps1');
	fs.writeFileSync(script, "'Printed by a service into the open folder' | Out-Printer -Name 'NeoPBX Fax'\r\n");
	const systemPrint = () =>
		ps(
			[
				`schtasks /create /tn neopbx-system-print /tr "powershell -NoProfile -ExecutionPolicy Bypass -File ${script}" /sc once /st 23:59 /ru SYSTEM /f | Out-Null`,
				'schtasks /run /tn neopbx-system-print | Out-Null'
			].join('\n')
		);
	const refusals = (from: number) => (fs.existsSync(log) ? fs.readFileSync(log).subarray(from).toString('utf8').split('fax.event refused foreign').length - 1 : 0);
	try {
		// While the app runs: the folder is there (as while a job of the account is released), and the
		// system prints. Taken out of the queue or written into the file, it is said once and never offered
		let from = fs.existsSync(log) ? fs.statSync(log).size : 0;
		fs.mkdirSync(ownSpool(), { recursive: true });
		systemPrint();
		await expect.poll(() => refusals(from), { timeout: 120_000 }).toBe(1);
		await expect.poll(() => jobsIn('NeoPBX Fax'), { timeout: 60_000 }).toBe(0);
		await expect.poll(() => fs.existsSync(own), { timeout: 30_000 }).toBe(false);
		await new Promise((r) => setTimeout(r, 15_000));
		expect(refusals(from)).toBe(1);
		expect(await senderOpen()).toBe(false);
		// While the app is closed nothing holds the system's job, so the spooler writes it into the folder.
		// The next start deletes the file nobody released and says so once
		await browser.close().catch(() => undefined);
		child.kill();
		await new Promise((r) => setTimeout(r, 5000));
		fs.mkdirSync(ownSpool(), { recursive: true });
		systemPrint();
		await expect.poll(() => fs.existsSync(own), { timeout: 120_000 }).toBe(true);
		await expect.poll(() => jobsIn('NeoPBX Fax'), { timeout: 60_000 }).toBe(0);
		from = fs.existsSync(log) ? fs.statSync(log).size : 0;
		await launch();
		const w = await systemPage();
		await expect.poll(() => refusals(from), { timeout: 120_000 }).toBe(1);
		await expect.poll(() => fs.existsSync(own), { timeout: 30_000 }).toBe(false);
		quietAt = Date.now() + 22_000;
		await new Promise((r) => setTimeout(r, 15_000));
		expect(refusals(from)).toBe(1);
		expect(await senderOpen()).toBe(false);
		await expect(w.locator('#offer')).toBeHidden();
	} finally {
		ps('schtasks /delete /tn neopbx-system-print /f | Out-Null');
	}
});

test('three documents printed in a row arrive as three printouts', async () => {
	test.setTimeout(240_000);
	// Windows writes every printout into the same file: the printer program
	// releases the account's jobs from the spooler one at a time
	for (const n of [1, 2, 3]) {
		const f = path.join(work, `note-${n}.txt`);
		fs.writeFileSync(f, [`Note ${n} of 3`, '', ...Array.from({ length: n * 5 }, (_, i) => `Line ${i + 1}`)].join('\r\n'));
		printText(f);
	}
	const w = await sender();
	await expect(w.getByText('2 more printouts waiting')).toBeVisible({ timeout: 120_000 });
	await w.getByRole('button', { name: 'Add its pages to this fax' }).click();
	await expect(w.getByText('1 more printout waiting')).toBeVisible();
	await w.getByRole('button', { name: 'Add its pages to this fax' }).click();
	await expect(w.locator('#files li')).toHaveCount(3);
	await expect(w.locator('#more')).toBeHidden();
	// Cancel loses nothing: the three wait again, offered, until they are discarded (#1549)
	await w.getByRole('button', { name: 'Cancel' }).click();
	await expect(w.getByRole('dialog', { name: 'New fax' })).toBeHidden();
	await expect(w.getByText(/^3 printouts waiting since /)).toBeVisible();
	await w.getByRole('button', { name: 'Discard' }).click();
	await expect(w.locator('#offer')).toBeHidden();
});

test('documents printed while the app is closed wait, and are offered with how many and since when once it runs again', async () => {
	test.setTimeout(360_000);
	await browser.close().catch(() => undefined);
	child.kill();
	await new Promise((r) => setTimeout(r, 5000));
	// Windows: the program took its spool folder away, so the spooler keeps the jobs; CUPS retries them
	if (win) await expect.poll(() => fs.existsSync(ownSpool()), { timeout: 30_000 }).toBe(false);
	for (const n of [1, 2]) {
		const f = path.join(work, `closed-${n}.txt`);
		fs.writeFileSync(f, [`Printed while NeoPBX was closed, ${n} of 2`, '', ...Array.from({ length: n * 4 }, (_, i) => `Line ${i + 1}`)].join('\r\n'));
		printText(f);
	}
	await new Promise((r) => setTimeout(r, 15_000));
	await launch();
	const w = await systemPage();
	await expect(w.getByText(/^2 printouts waiting since /)).toBeVisible({ timeout: 180_000 });
	quietAt = Date.now() + 22_000;
	// Offered, never opened by itself
	expect(await senderOpen()).toBe(false);
	await w.getByRole('button', { name: 'Open', exact: true }).click();
	await expect(w.getByRole('dialog', { name: 'New fax' })).toBeVisible();
	await expect(w.getByText('1 more printout waiting')).toBeVisible();
	await w.getByRole('button', { name: 'Add its pages to this fax' }).click();
	await expect(w.locator('#files li')).toHaveCount(2);
	await w.getByRole('button', { name: 'Cancel' }).click();
	await expect(w.getByRole('dialog', { name: 'New fax' })).toBeHidden();
	await w.getByRole('button', { name: 'Discard' }).click();
	await expect(w.locator('#offer')).toBeHidden();
	if (win) {
		printText(path.join(work, 'offer.txt'));
		await sender();
		await expect(w.locator('#files li')).toHaveCount(1);
		await w.getByRole('button', { name: 'Cancel' }).click();
		await w.getByRole('button', { name: 'Discard' }).click();
		await expect(w.locator('#offer')).toBeHidden();
	}
});

/** Runs a PowerShell script as another local account (a scheduled task) and returns what it printed. */
async function asAccount(name: string, pw: string, body: string): Promise<string> {
	const id = Math.random().toString(36).slice(2, 10);
	const out = path.join('C:\\Users\\Public', `neopbx-${id}.txt`);
	const script = path.join('C:\\Users\\Public', `neopbx-${id}.ps1`);
	fs.writeFileSync(script, `& {\r\n${body}\r\n} *>&1 | Out-File '${out}' -Encoding utf8\r\n'END-OF-RUN' | Out-File '${out}' -Append -Encoding utf8\r\n`);
	ps(
		[
			`schtasks /create /tn neopbx-${id} /tr "powershell -NoProfile -ExecutionPolicy Bypass -File ${script}" /sc once /st 23:59 /ru ${name} /rp '${pw}' /f | Out-Null`,
			`schtasks /run /tn neopbx-${id} | Out-Null`
		].join('\n')
	);
	await expect.poll(() => (fs.existsSync(out) ? fs.readFileSync(out, 'utf8') : ''), { timeout: 180_000 }).toContain('END-OF-RUN');
	ps(`schtasks /delete /tn neopbx-${id} /f | Out-Null`);
	return fs.readFileSync(out, 'utf8').replace('END-OF-RUN', '').trim();
}

test('a second, standard account gets its own printer from an administrator, prints only to itself, and removes it itself', async () => {
	test.setTimeout(600_000);
	test.skip(!win, 'Windows: on macOS a standard account sets the printer up through the system password dialog');
	const pw = `Fx-${Math.random().toString(36).slice(2, 10)}-9a!`;
	// Each account installs the app in its own profile; the runner's install is in an administrator's profile, which a
	// standard account cannot read, so the account gets the same program where it can
	const program = path.join('C:\\Users\\Public', 'neopbx-fax-printer.exe');
	fs.copyFileSync(path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe'), program);
	ps(
		[
			`New-LocalUser -Name faxstd -Password (ConvertTo-SecureString '${pw}' -AsPlainText -Force) -PasswordNeverExpires | Out-Null`,
			"Add-LocalGroupMember -Group 'Users' -Member faxstd -ErrorAction SilentlyContinue",
			"Add-LocalGroupMember -Group 'Performance Log Users' -Member faxstd"
		].join('\n')
	);
	try {
		const appData = (await asAccount('faxstd', pw, '$env:APPDATA')).split(/\r?\n/).pop()!.trim();
		const dir = path.join(appData, 'NeoPBX', 'fax-printer');
		// The printer writes into the account's local AppData (P140)
		const localData = (await asAccount('faxstd', pw, '$env:LOCALAPPDATA')).split(/\r?\n/).pop()!.trim();
		const spoolDir = path.join(localData, 'NeoPBX', 'fax-printer', 'spool');
		// Windows lets a standard account add no printer: the app says an administrator is needed
		const self = await asAccount('faxstd', pw, `& '${program}' add --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
		console.log(self);
		expect(self).toContain('"state":"needs-admin"');
		expect(printers()).not.toContain('NeoPBX Fax (faxstd)');
		// What Windows shows a second account of the first account's printer, which it has no rights on
		const seen = await asAccount('faxstd', pw, "Get-Printer | ForEach-Object { 'seen: ' + $_.Name }");
		console.log(`the second account's printers: ${seen.replace(/\r?\n/g, ', ')}`);
		console.log(`WINDOWS: a second account ${/seen: NeoPBX Fax(\r?\n|$)/.test(seen) ? 'sees' : 'does not see'} the first account's "NeoPBX Fax"`);
		// A junction the account puts in its folder does not lead the administrator's step elsewhere
		const elsewhere = 'C:\\neopbx-elsewhere';
		console.log(await asAccount('faxstd', pw, `Remove-Item -Recurse -Force '${spoolDir}' -ErrorAction SilentlyContinue; cmd /c mklink /J "${spoolDir}" "${elsewhere}"`));
		const led = (() => {
			try {
				return execFileSync(program, ['add', '--dir', dir, '--account', 'faxstd'], { encoding: 'utf8' });
			} catch (e) {
				return String((e as { stdout?: string }).stdout ?? e);
			}
		})();
		console.log('Windows setup with a junction (expected refusal):', led);
		expect(led).toContain('not a plain folder');
		expect(printers()).not.toContain('NeoPBX Fax (faxstd)');
		expect(fs.existsSync(elsewhere)).toBe(false);
		const restored = await asAccount('faxstd', pw, [
			"$ErrorActionPreference = 'Stop'",
			`cmd /c rmdir "${spoolDir}"`,
			"if ($LASTEXITCODE -ne 0) { throw 'could not remove the junction' }",
			`New-Item -ItemType Directory -Path '${spoolDir}' | Out-Null`,
			`$folder = Get-Item -LiteralPath '${spoolDir}' -Force`,
			"if (-not $folder.PSIsContainer -or ($folder.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'spool folder not restored' }",
			"'plain directory restored'"
		].join('\n'));
		expect(restored).toBe('plain directory restored');
		expect(fs.lstatSync(spoolDir).isDirectory()).toBe(true);
		// What the admin prompt does: an administrator sets it up for the account
		const admin = execFileSync(program, ['add', '--dir', dir, '--account', 'faxstd'], { encoding: 'utf8' });
		console.log('Windows setup after restoring the plain folder:', admin);
		expect(admin).toContain('"state":"ready"');
		// The first account's printer has the plain name: the administrator's step names this one after the account
		expect(admin).toContain('"name":"NeoPBX Fax (faxstd)"');
		expect(printers()).toContain(path.join(ownSpool(), 'printout.pdf'));
		expect(printers()).toContain(path.join(spoolDir, 'printout.pdf'));
		const name = printers().split('\n').find((l) => l.includes(spoolDir))!.split(' | ')[0]!.trim();
		// Only the account prints to it (P146): this elevated administrator is refused too
		const asAdmin = adminPrint(name);
		console.log(`an administrator's print: ${asAdmin}`);
		expect(asAdmin).toMatch(/^refused/);
		for (const flags of [[], ['--admin']]) {
			const result = spawnSync(program, ['remove', '--dir', dir, ...flags], { encoding: 'utf8' });
			expect(result.status, result.stdout + result.stderr).toBe(3);
			expect(JSON.parse(result.stdout)).toMatchObject({ state: 'stuck', name });
			expect(printers()).toContain(name);
			expect(printers()).toContain(path.join(ownSpool(), 'printout.pdf'));
		}
		// The account prints to it, and the spooler writes the printout into its folder as the account
		// (its own app would take it from there; none runs for it here)
		const printed = await asAccount('faxstd', pw, `'Standard account test page' | Out-Printer -Name '${name}'; 'printed'`);
		console.log(printed);
		const file = path.join(spoolDir, 'printout.pdf');
		await expect.poll(() => fs.existsSync(file), { timeout: 60_000 }).toBe(true);
		const owner = ps(`(Get-Acl '${file}').Owner`).trim();
		console.log(`printout owner: ${owner}`);
		expect(owner).toMatch(/faxstd$/i);
		// Each account gets only its own printouts: this account's print opened nothing in the first account's app,
		// and the first account's print reaches its own sender and leaves this account's folder alone
		await new Promise((r) => setTimeout(r, 15_000));
		expect(await senderOpen()).toBe(false);
		await afterBacklog();
		const before = fs.statSync(file).mtimeMs;
		const own = path.join(work, 'own.txt');
		fs.writeFileSync(own, 'The first account prints while the second one has its printer too');
		printText(own);
		const w = await sender();
		await expect(w.locator('#files li')).toHaveCount(1);
		await w.getByRole('button', { name: 'Cancel' }).click();
		await w.getByRole('button', { name: 'Discard' }).click();
		await expect(w.locator('#offer')).toBeHidden();
		expect(fs.statSync(file).mtimeMs).toBe(before);
		expect(fs.readdirSync(spoolDir)).toEqual(['printout.pdf']);
		// And takes it out with its own rights, as at sign-out and on uninstalling
		const removed = await asAccount('faxstd', pw, `& '${program}' remove --dir '${dir}'; 'exit ' + $LASTEXITCODE`);
		console.log(removed);
		expect(removed).toContain('exit 0');
		expect(printers()).not.toContain(name);
	} finally {
		removeTestPrinters('NeoPBX Fax (faxstd)*');
		ps('Remove-LocalUser -Name faxstd -ErrorAction SilentlyContinue');
	}
});

test("Windows: a standard account's printer from before keeps working until an administrator points it at the local AppData, also one that has the account's descriptor already", async () => {
	test.setTimeout(600_000);
	test.skip(!win, 'the spool folder is Windows only');
	const pw = `Fx-${Math.random().toString(36).slice(2, 10)}-9b!`;
	const program = path.join('C:\\Users\\Public', 'neopbx-fax-printer.exe');
	fs.copyFileSync(path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe'), program);
	ps(
		[
			`New-LocalUser -Name faxold -Password (ConvertTo-SecureString '${pw}' -AsPlainText -Force) -PasswordNeverExpires | Out-Null`,
			"Add-LocalGroupMember -Group 'Users' -Member faxold -ErrorAction SilentlyContinue",
			// The group's right to log on as a batch job lets the scheduled tasks run as the account
			"Add-LocalGroupMember -Group 'Performance Log Users' -Member faxold"
		].join('\n')
	);
	const name = 'NeoPBX Fax (faxold)';
	try {
		const lines = (await asAccount('faxold', pw, '$env:APPDATA; $env:LOCALAPPDATA')).split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
		const [appData, localData] = lines.slice(-2) as [string, string];
		const dir = path.join(appData, 'NeoPBX', 'fax-printer');
		const old = path.join(dir, 'spool', 'printout.pdf');
		const local = path.join(localData, 'NeoPBX', 'fax-printer', 'spool', 'printout.pdf');
		const sid = ps("(New-Object System.Security.Principal.NTAccount('faxold')).Translate([System.Security.Principal.SecurityIdentifier]).Value").trim();
		// The account's folder as its app made it, and its printer from before, with the account's descriptor
		// already (P146a): the administrator's step has to take the rights it needs before re-pointing it
		console.log(await asAccount('faxold', pw, `New-Item -ItemType Directory -Force -Path '${path.dirname(old)}' | Out-Null; 'made'`));
		oldPrinter(name, old, sid, 'account');
		// Its app's first start after the update: the account may not change the printer, so it stays as it was
		const first = await asAccount('faxold', pw, `& '${program}' add --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
		console.log(first);
		expect(first).toContain('"state":"ready"');
		expect(first).toContain('"move":true');
		expect(printers()).toContain(old);
		// And works as before: a print lands in its old folder
		console.log(await asAccount('faxold', pw, `'Printed before the administrator came' | Out-Printer -Name '${name}'; 'printed'`));
		await expect.poll(() => fs.existsSync(old), { timeout: 60_000 }).toBe(true);
		// Without its folder the next job waits in the queue (the spooler keeps it with an error); the
		// administrator's step points the printer at the local folder, and the job prints there
		fs.rmSync(path.dirname(old), { recursive: true, force: true });
		console.log(await asAccount('faxold', pw, `'Waits through the move' | Out-Printer -Name '${name}'; 'printed'`));
		await expect.poll(() => jobsIn(name), { timeout: 60_000 }).toBe(1);
		console.log(await asAccount('faxold', pw, `New-Item -ItemType Directory -Force -Path '${path.dirname(local)}' | Out-Null; 'made'`));
		// A printer from before that lets another account print as well is not the account's: the step
		// leaves it as it is, and the account's own printer keeps working until an administrator sorts it out
		const account = `O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;${sid})(A;CIIO;GX;;;${sid})(A;OIIO;RPWPSDRC;;;${sid})(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)`;
		setPrinterAccess(name, account + '(A;;SWRC;;;BU)');
		const shared = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
		console.log(shared);
		expect(shared).toContain('"move":true');
		expect(printers()).toContain(old);
		expect(printers()).not.toContain(local);
		setPrinterAccess(name, account);
		const moved = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
		console.log(moved);
		expect(moved).toContain('"state":"ready"');
		expect(moved).not.toContain('"move":true');
		// The step gave it the account's descriptor: an administrator's print is refused now
		expect(adminPrint(name)).toMatch(/^refused/);
		expect(printers()).toContain(local);
		expect(printers()).not.toContain(old);
		// The job that waited through the move prints into the local folder
		await expect.poll(() => fs.existsSync(local), { timeout: 180_000 }).toBe(true);
		// An elevated step cut off after taking the rights leaves the administrators able to print: the next
		// administrator's step finds that and puts the account's descriptor back
		setPrinterAccess(name, account + '(A;;LCSWSDRCWDWO;;;BA)');
		const again = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
		console.log(again);
		expect(again).toContain('"state":"ready"');
		expect(adminPrint(name)).toMatch(/^refused/);
		expect(printers()).toContain(local);
		// The account's own program does not call such a printer ready either, nor one a step cut off before
		// its last line left with Windows' default, which lets every account print: it needs setting up, and
		// the administrator's step puts the account's descriptor back
		const windowsDefault =
			'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRC;;;WD)(A;CIIO;GX;;;WD)(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)(A;;LCSWDTSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)';
		for (const cut of [account + '(A;;LCSWSDRCWDWO;;;BA)', windowsDefault]) {
			setPrinterAccess(name, cut);
			const own = await asAccount('faxold', pw, `& '${program}' add --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
			console.log(own);
			expect(own).not.toContain('"state":"ready"');
			expect(own).toContain('"state":"needs-admin"');
			const fixed = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
			console.log(fixed);
			expect(fixed).toContain('"state":"ready"');
			expect(adminPrint(name)).toMatch(/^refused/);
		}
	} finally {
		removeTestPrinters('NeoPBX Fax (faxold)*');
		ps('Remove-LocalUser -Name faxold -ErrorAction SilentlyContinue');
	}
});

test('an administrator with a filtered token removes the printer without a prompt', async () => {
	test.setTimeout(300_000);
	test.skip(!win, 'Windows only');
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	const dir = path.join(userData(), 'fax-printer');
	const out = path.join('C:\\Users\\Public', 'neopbx-filtered.txt');
	const registration = path.join(dir, 'state.json');
	const original = JSON.parse(fs.readFileSync(registration, 'utf8'));
	expect(original.registered).toBe(true);
	const cmd = path.join('C:\\Users\\Public', 'neopbx-filtered.cmd');
	fs.rmSync(out, { force: true });
	fs.writeFileSync(cmd, `@"${program}" remove --dir "${dir}" > "${out}" 2>&1\r\n`);
	// runas /trustlevel:0x20000 runs with the administrators group for deny only, as an admin's token with UAC on
	execFileSync('runas', ['/trustlevel:0x20000', cmd], { stdio: 'ignore' });
	await expect.poll(() => (fs.existsSync(out) ? fs.readFileSync(out, 'utf8') : ''), { timeout: 60_000 }).toContain('"state"');
	console.log(fs.readFileSync(out, 'utf8'));
	await expect.poll(hasPrinter, { timeout: 60_000 }).toBe(false);
	// The app puts it back while the person is signed in
	await expect.poll(() => fs.existsSync(registration)).toBe(false);
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
	await expect.poll(() => fs.existsSync(registration), { timeout: 30_000 }).toBe(true);
	expect(JSON.parse(fs.readFileSync(registration, 'utf8'))).toEqual(original);
});

test('signing out of the phone system takes the printer away, signing in brings it back', async () => {
	fake.state.signedIn = false;
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(false);
	fake.state.signedIn = true;
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
});

test("the elevated step removes the account's own printer", async () => {
	test.setTimeout(300_000);
	test.skip(!win, 'Windows only');
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	const dir = path.join(userData(), 'fax-printer');
	// Remove the printer in Settings when the account's own rights do not do it: the elevated step finds the
	// account's own security descriptor on the printer and takes it out
	const out = execFileSync(program, ['remove', '--dir', dir, '--admin'], { encoding: 'utf8' });
	expect(out).toContain('"state":"off"');
	await expect.poll(hasPrinter, { timeout: 60_000 }).toBe(false);
	// Signing out and in again puts it back with its state written, for the uninstaller
	fake.state.signedIn = false;
	await reloadSystem();
	await new Promise((r) => setTimeout(r, 5000));
	fake.state.signedIn = true;
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
	await expect.poll(() => fs.existsSync(path.join(dir, 'state.json')), { timeout: 60_000 }).toBe(true);
});

test('uninstalling removes the printer', async () => {
	test.skip(!win, 'a macOS app is removed by dragging it to the Bin, with no step of its own (docs/desktop-fax.md)');
	await browser.close().catch(() => undefined);
	child.kill();
	await new Promise((r) => setTimeout(r, 3000));
	const uninstaller = path.join(path.dirname(exe), 'Uninstall NeoPBX.exe');
	execFileSync(uninstaller, ['/S'], { stdio: 'ignore' });
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(false);
});
