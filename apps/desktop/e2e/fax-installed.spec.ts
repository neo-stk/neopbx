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
	// Windows adds the administrator who added the printer to its descriptor: the set-up step of P146a
	// sets the account's descriptor whole as its last line, and so does this
	if (descriptor === 'account') {
		const who = sid || ps('([System.Security.Principal.WindowsIdentity]::GetCurrent()).User.Value').trim();
		setPrinterAccess(
			name,
			`O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;${who})(A;CIIO;GX;;;${who})(A;OIIO;RPWPSDRC;;;${who})(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)`
		);
	}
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
/**
 * Windows: a printer's owner by SID; with set, first makes that account the owner (as a printer from before
 * may have, with the restore privilege an administrator holds).
 */
function printerOwner(name: string, set?: string): string {
	return ps(
		[
			"$ErrorActionPreference = 'Stop'",
			"Add-Type -TypeDefinition @'",
			'using System;',
			'using System.ComponentModel;',
			'using System.Runtime.InteropServices;',
			'using System.Security.Principal;',
			'public static class E2ePrinterOwner {',
			'  [DllImport("advapi32.dll", CharSet = CharSet.Unicode)] static extern uint GetNamedSecurityInfo(string name, int type, int info, out IntPtr owner, IntPtr group, IntPtr dacl, IntPtr sacl, out IntPtr sd);',
			'  [DllImport("advapi32.dll", CharSet = CharSet.Unicode)] static extern uint SetNamedSecurityInfo(string name, int type, int info, byte[] owner, IntPtr group, IntPtr dacl, IntPtr sacl);',
			'  [DllImport("advapi32.dll", SetLastError = true)] static extern bool OpenProcessToken(IntPtr process, int access, out IntPtr token);',
			'  [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool LookupPrivilegeValue(string system, string name, out long luid);',
			'  [StructLayout(LayoutKind.Sequential, Pack = 4)] struct Privileges { public int Count; public long Luid; public int Attributes; }',
			'  [DllImport("advapi32.dll", SetLastError = true)] static extern bool AdjustTokenPrivileges(IntPtr token, bool none, ref Privileges state, int length, IntPtr previous, IntPtr returned);',
			'  [DllImport("kernel32.dll")] static extern IntPtr GetCurrentProcess();',
			'  public static string Get(string name) {',
			'    IntPtr owner, sd;',
			'    uint r = GetNamedSecurityInfo(name, 3, 1, out owner, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero, out sd);',
			'    if (r != 0) throw new Win32Exception((int)r);',
			'    return new SecurityIdentifier(owner).Value;',
			'  }',
			'  public static void Set(string name, string sid) {',
			'    IntPtr token; long luid;',
			'    if (!OpenProcessToken(GetCurrentProcess(), 0x28, out token) || !LookupPrivilegeValue(null, "SeRestorePrivilege", out luid)) throw new Win32Exception();',
			'    var p = new Privileges { Count = 1, Luid = luid, Attributes = 2 };',
			'    if (!AdjustTokenPrivileges(token, false, ref p, 0, IntPtr.Zero, IntPtr.Zero)) throw new Win32Exception();',
			'    var s = new SecurityIdentifier(sid); var b = new byte[s.BinaryLength]; s.GetBinaryForm(b, 0);',
			'    uint r = SetNamedSecurityInfo(name, 3, 1, b, IntPtr.Zero, IntPtr.Zero, IntPtr.Zero);',
			'    if (r != 0) throw new Win32Exception((int)r);',
			'  }',
			'}',
			"'@",
			set ? `[E2ePrinterOwner]::Set('${name.replace(/'/g, "''")}', '${set}')` : '',
			`[E2ePrinterOwner]::Get('${name.replace(/'/g, "''")}')`
		].join('\n')
	)
		.trim()
		.split(/\r?\n/)
		.pop()!
		.trim();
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
	// Windows answers a refused pause or resume with a code, not an error
	const code = ps(`(Invoke-CimMethod -InputObject (Get-CimInstance Win32_Printer -Filter "Name='${name.replace(/'/g, "''")}'") -MethodName ${pause ? 'Pause' : 'Resume'}).ReturnValue`).trim();
	if (code !== '0') throw new Error(`${pause ? 'pausing' : 'resuming'} ${name}: ${code}`);
}
const jobsIn = (name: string) => Number(ps(`@(Get-PrintJob -PrinterName '${name.replace(/'/g, "''")}' -ErrorAction SilentlyContinue).Count`).trim());

async function launch(): Promise<void> {
	child = spawn(exe, [`--remote-debugging-port=${DEBUG_PORT}`, '--lang=en-US'], { stdio: 'ignore', detached: false, env: { ...process.env, LANG: 'en_US.UTF-8' } });
	try {
		await expect
			.poll(async () => fetch(`http://127.0.0.1:${DEBUG_PORT}/json/version`).then((r) => r.ok).catch(() => false), { timeout: 60_000 })
			.toBe(true);
	} catch (e) {
		// Another copy of the app that kept running takes the start over (single instance): say which
		console.log(win ? ps("Get-Process | Where-Object { $_.Path -like '*NeoPBX*' } | Format-Table Id,Path -AutoSize | Out-String -Width 300") : execFileSync('ps', ['-axo', 'pid,command'], { encoding: 'utf8' }).split('\n').filter((l) => /NeoPBX|neopbx/.test(l)).join('\n'));
		throw e;
	}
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
		// The spooler's own record of each job, read when a printout does not arrive
		ps('wevtutil sl Microsoft-Windows-PrintService/Operational /e:true');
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
	try {
		await expect(w.getByText(/^1 printout waiting since /)).toBeVisible({ timeout: 180_000 });
	} finally {
		// What the queue did with the job, for a run where it never arrives
		console.log(ps(`Get-PrintJob -PrinterName 'NeoPBX Fax' -ErrorAction SilentlyContinue | Format-Table Id,JobStatus,UserName,DocumentName -AutoSize | Out-String -Width 300; Get-WinEvent -LogName Microsoft-Windows-PrintService/Operational -MaxEvents 40 -ErrorAction SilentlyContinue | Format-Table TimeCreated,Id,Message -AutoSize -Wrap | Out-String -Width 300`));
	}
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

// P146b: the account's printer that other accounts may print to is repaired by each set-up in place:
// never a second printer, the account's queue kept (here the plain-named printer of the first account)
test("Windows: a printer others may print to is repaired in place by each set-up, with the account's queue", async () => {
	test.skip(!win, 'Windows only');
	test.setTimeout(300_000);
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	const dir = path.join(userData(), 'fax-printer');
	const sid = ps('([System.Security.Principal.WindowsIdentity]::GetCurrent()).User.Value').trim();
	const account = `O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;${sid})(A;CIIO;GX;;;${sid})(A;OIIO;RPWPSDRC;;;${sid})(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)`;
	pausePrinter('NeoPBX Fax', true);
	try {
		ps(`'Waits through the repair' | Out-Printer -Name 'NeoPBX Fax'`);
		await expect.poll(() => jobsIn('NeoPBX Fax'), { timeout: 60_000 }).toBe(1);
		for (const press of [1, 2]) {
			setPrinterAccess('NeoPBX Fax', account + '(A;;SWRC;;;BU)');
			const out = execFileSync(program, ['add', '--dir', dir], { encoding: 'utf8' });
			console.log(`set-up ${press}: ${out}`);
			expect(out).toContain('"state":"ready"');
			expect(printers().split(/\r?\n/).map((l) => l.trim()).filter((l) => l.startsWith('NeoPBX Fax'))).toEqual([`NeoPBX Fax | ${path.join(ownSpool(), 'printout.pdf')}`]);
			expect(jobsIn('NeoPBX Fax')).toBe(1);
		}
	} finally {
		ps(`Get-PrintJob -PrinterName 'NeoPBX Fax' -ErrorAction SilentlyContinue | Remove-PrintJob`);
		pausePrinter('NeoPBX Fax', false);
	}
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

test('Windows: a print of the system, and a file a program of the system writes into the spool folder, are each said once, never a printout', async () => {
	test.skip(!win, 'Windows only');
	test.setTimeout(360_000);
	const log = path.join(userData(), 'logs', 'desktop.log');
	const own = path.join(ownSpool(), 'printout.pdf');
	const script = path.join('C:\\Users\\Public', 'neopbx-system-print.ps1');
	fs.writeFileSync(script, "'Printed by a service into the open folder' | Out-Printer -Name 'NeoPBX Fax'\r\n");
	const asSystem = (file: string) =>
		ps(
			[
				`schtasks /create /tn neopbx-system-print /tr "powershell -NoProfile -ExecutionPolicy Bypass -File ${file}" /sc once /st 23:59 /ru SYSTEM /f | Out-Null`,
				'schtasks /run /tn neopbx-system-print | Out-Null'
			].join('\n')
		);
	const systemPrint = () => asSystem(script);
	// A program of the system that writes a document into the account's folder itself
	const pdf = path.join('C:\\Users\\Public', 'neopbx-system.pdf');
	fs.writeFileSync(pdf, testPdf(1));
	const writer = path.join('C:\\Users\\Public', 'neopbx-system-write.ps1');
	fs.writeFileSync(writer, `Copy-Item -LiteralPath '${pdf}' -Destination '${own}'\r\n`);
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
		// While the app is closed a print of the system does not land in the account's folder: Windows
		// fails to write it there and it waits in the queue. A program of the system can still write the
		// file itself. The next start deletes the file nobody released and says so once
		await browser.close().catch(() => undefined);
		child.kill();
		// The printer program ends once the app is gone; until then it would delete the file at once
		await expect
			.poll(() => Number(ps("@(Get-Process -Name 'neopbx-fax-printer' -ErrorAction SilentlyContinue).Count").trim()), { timeout: 60_000 })
			.toBe(0);
		// P146b (6): a printout waits in the account's folder (for sign-in) and the system prints to the
		// account's printer, with nothing of the program's running to take that print out. Windows does not
		// write the system's print into the account's folder: its job stays in the queue with an error, and
		// the waiting printout stays as it was
		fs.mkdirSync(ownSpool(), { recursive: true });
		const waiting = testPdf(2);
		fs.writeFileSync(own, waiting);
		systemPrint();
		const landed = () => {
			if (Buffer.compare(fs.readFileSync(own), waiting) !== 0) return 'written into the folder';
			const failed = ps(`@(Get-PrintJob -PrinterName 'NeoPBX Fax' -ErrorAction SilentlyContinue | Where-Object { "$($_.JobStatus)" -like '*Error*' }).Count`).trim();
			return failed === '0' ? 'not yet' : 'refused by Windows';
		};
		await expect.poll(landed, { timeout: 120_000 }).not.toBe('not yet');
		await new Promise((r) => setTimeout(r, 30_000));
		console.log(ps(`Get-PrintJob -PrinterName 'NeoPBX Fax' -ErrorAction SilentlyContinue | Format-Table Id,JobStatus,UserName -AutoSize | Out-String -Width 200`));
		expect(landed()).toBe('refused by Windows');
		ps(`Get-PrintJob -PrinterName 'NeoPBX Fax' -ErrorAction SilentlyContinue | Remove-PrintJob`);
		fs.rmSync(own, { force: true });
		asSystem(writer);
		await expect.poll(() => fs.existsSync(own), { timeout: 60_000 }).toBe(true);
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

/** The printer at sign-in (docs/desktop-fax.md): what agent.json in the printer's folder says of it, null when it does not answer. */
async function agent(): Promise<{ pid: number; port: number; token: string } | null> {
	try {
		const a = JSON.parse(fs.readFileSync(path.join(userData(), 'fax-printer', 'agent.json'), 'utf8')) as { pid: number; port: number; token: string };
		const r = await fetch(`http://127.0.0.1:${a.port}/app/printer`, { headers: { authorization: `Bearer ${a.token}` } });
		return r.ok ? a : null;
	} catch {
		return null;
	}
}
async function agentPrintouts(): Promise<number> {
	const a = await agent();
	if (!a) return -1;
	const r = await fetch(`http://127.0.0.1:${a.port}/app/printouts`, { headers: { authorization: `Bearer ${a.token}` } });
	return r.ok ? ((await r.json()) as unknown[]).length : -1;
}
/** Whether the system starts the printer at the account's sign-in. */
function startsAtSignIn(): boolean {
	if (!win) return fs.existsSync(path.join(os.homedir(), 'Library', 'LaunchAgents', 'org.neopbx.fax-printer.plist'));
	try {
		execFileSync('reg', ['query', 'HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Run', '/v', 'NeoPBX Fax'], { stdio: 'ignore' });
		return true;
	} catch {
		return false;
	}
}

function elevatedWindows(): boolean {
	return win && ps('([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)').trim() === 'True';
}
/** Ends every NeoPBX app process: the one the test started and one the link started. */
function endApp(): void {
	child?.kill();
	try {
		if (win) execFileSync('taskkill', ['/F', '/IM', path.basename(exe)], { stdio: 'ignore' });
		else execFileSync('pkill', ['-f', `${path.dirname(exe)}/`], { stdio: 'ignore' });
	} catch {
		// none left
	}
	if (win) return;
	// A copy the system opened through the fax link quits in its own time; the next start must not find it
	const running = () => {
		try {
			execFileSync('pgrep', ['-f', `${path.dirname(exe)}/`], { stdio: 'ignore' });
			return true;
		} catch {
			return false;
		}
	};
	for (let i = 0; i < 75 && running(); i++) execFileSync('sleep', ['0.2']);
	if (running()) {
		try {
			execFileSync('pkill', ['-9', '-f', `${path.dirname(exe)}/`], { stdio: 'ignore' });
		} catch {
			// gone meanwhile
		}
	}
}

test('Windows: the printer program opens no window, also when Windows starts it at sign-in', async () => {
	test.skip(!win, 'console windows are Windows only');
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	// A program of the Windows GUI subsystem (2) gets no console; a console program (3) one per start
	const image = fs.readFileSync(program);
	expect(image.readUInt16LE(image.readUInt32LE(0x3c) + 24 + 68)).toBe(2);
	// Started the way Explorer starts the sign-in entry (ShellExecute), not detached as the app starts it
	const out = ps(
		[
			"$ErrorActionPreference = 'Stop'",
			`$p = Start-Process -FilePath '${program}' -ArgumentList 'serve','--port=18699','--secret=windowcheckwindowcheckwindowcheck0' -PassThru`,
			'Start-Sleep -Seconds 3',
			"$consoles = @(Get-CimInstance Win32_Process -Filter \"ParentProcessId=$($p.Id)\" | Where-Object { $_.Name -match 'conhost|OpenConsole|WindowsTerminal' }).Count",
			'$window = (Get-Process -Id $p.Id).MainWindowHandle',
			'Stop-Process -Id $p.Id -Force',
			'"consoles=$consoles window=$window"'
		].join('\n')
	).trim();
	console.log(out);
	expect(out).toBe('consoles=0 window=0');
});

test('documents printed while the app is closed wait for the app, which starts without a prompt when background printing is available', async () => {
	test.setTimeout(420_000);
	const background = !elevatedWindows();
	await expect.poll(async () => !!(await agent()), { timeout: 60_000 }).toBe(background);
	expect(startsAtSignIn()).toBe(background);
	const before = (await agent())!;
	await browser.close().catch(() => undefined);
	endApp();
	await new Promise((r) => setTimeout(r, 5000));
	if (background) expect((await agent())?.pid).toBe(before.pid);
	// Windows without the printer at sign-in: the program took its spool folder away, so the spooler keeps the jobs
	else if (win) await expect.poll(() => fs.existsSync(ownSpool()), { timeout: 30_000 }).toBe(false);
	for (const n of [1, 2]) {
		const f = path.join(work, `closed-${n}.txt`);
		fs.writeFileSync(f, [`Printed while NeoPBX was closed, ${n} of 2`, '', ...Array.from({ length: n * 4 }, (_, i) => `Line ${i + 1}`)].join('\r\n'));
		printText(f);
	}
	if (background) {
		await expect.poll(agentPrintouts, { timeout: 240_000 }).toBe(2);
		endApp();
		await new Promise((r) => setTimeout(r, 3000));
	} else {
		await new Promise((resolve) => setTimeout(resolve, 15_000));
	}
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
	if (background) expect((await agent())?.pid).toBe(before.pid);
});

/**
 * A script that counts the running account's jobs on a printer through winspool (OpenPrinter, EnumJobs), and
 * with drop deletes them (SetJob): the account's descriptor leaves administrators no right to them through CIM.
 */
function ownJobs(printer: string, drop: boolean, control: 'pause' | 'resume' | null = null): string {
	// SetJob's commands: 1 pauses, 2 resumes, 5 deletes; pausing and resuming only the account's own jobs
	const command = drop ? 5 : control === 'pause' ? 1 : control === 'resume' ? 2 : 0;
	return [
		"Add-Type -TypeDefinition @'",
		'using System;',
		'using System.ComponentModel;',
		'using System.Runtime.InteropServices;',
		'public static class E2eOwnJobs {',
		'  [StructLayout(LayoutKind.Sequential)] struct Defaults { public IntPtr Datatype; public IntPtr DevMode; public int Access; }',
		'  [StructLayout(LayoutKind.Sequential)] struct JobInfo1 { public int JobId; public IntPtr Printer, Machine, User, Document, Datatype, Status; public int StatusCode, Priority, Position, TotalPages, PagesPrinted; public long Submitted1, Submitted2; }',
		'  [DllImport("winspool.drv", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool OpenPrinter(string name, out IntPtr h, ref Defaults d);',
		'  [DllImport("winspool.drv", SetLastError = true)] static extern bool ClosePrinter(IntPtr h);',
		'  [DllImport("winspool.drv", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool EnumJobs(IntPtr h, int first, int count, int level, IntPtr buf, int size, out int needed, out int returned);',
		'  [DllImport("winspool.drv", SetLastError = true)] static extern bool SetJob(IntPtr h, int id, int level, IntPtr job, int command);',
		'  public static int Jobs(string name, int command) {',
		'    var d = new Defaults { Access = 8 };',
		'    IntPtr h;',
		'    if (!OpenPrinter(name, out h, ref d)) throw new Win32Exception();',
		'    try {',
		'      int needed, count;',
		'      EnumJobs(h, 0, 100, 1, IntPtr.Zero, 0, out needed, out count);',
		'      if (needed == 0) return 0;',
		'      IntPtr buf = Marshal.AllocHGlobal(needed);',
		'      try {',
		'        if (!EnumJobs(h, 0, 100, 1, buf, needed, out needed, out count)) throw new Win32Exception();',
		'        int size = Marshal.SizeOf(typeof(JobInfo1));',
		'        for (int i = 0; i < count; i++) {',
		'          var job = (JobInfo1)Marshal.PtrToStructure(new IntPtr(buf.ToInt64() + i * size), typeof(JobInfo1));',
		'          if ((command == 1 || command == 2) && !string.Equals(Marshal.PtrToStringUni(job.User), Environment.UserName, StringComparison.OrdinalIgnoreCase)) continue;',
		'          if (command != 0 && !SetJob(h, job.JobId, 0, IntPtr.Zero, command)) throw new Win32Exception();',
		'        }',
		'        return count;',
		'      } finally { Marshal.FreeHGlobal(buf); }',
		'    } finally { ClosePrinter(h); }',
		'  }',
		'}',
		"'@",
		`'${drop ? 'deleted' : (control ?? 'jobs')} ' + [E2eOwnJobs]::Jobs('${printer.replace(/'/g, "''")}', ${command})`
	].join('\r\n');
}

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

/** Starts a program of the account that keeps running: its process id, and how to end it. */
async function accountProcess(name: string, pw: string): Promise<{ pid: number; end: () => void }> {
	const id = Math.random().toString(36).slice(2, 10);
	const out = path.join('C:\\Users\\Public', `neopbx-${id}.pid`);
	const script = path.join('C:\\Users\\Public', `neopbx-${id}.ps1`);
	fs.writeFileSync(script, `Set-Content -LiteralPath '${out}' -Value $PID\r\nStart-Sleep 600\r\n`);
	ps(
		[
			`schtasks /create /tn neopbx-${id} /tr "powershell -NoProfile -ExecutionPolicy Bypass -File ${script}" /sc once /st 23:59 /ru ${name} /rp '${pw}' /f | Out-Null`,
			`schtasks /run /tn neopbx-${id} | Out-Null`
		].join('\n')
	);
	await expect.poll(() => (fs.existsSync(out) ? fs.readFileSync(out, 'utf8').trim() : ''), { timeout: 120_000 }).toMatch(/^\d+$/);
	const pid = Number(fs.readFileSync(out, 'utf8').trim());
	return {
		pid,
		end: () => {
			ps(`Stop-Process -Id ${pid} -Force -ErrorAction SilentlyContinue; schtasks /delete /tn neopbx-${id} /f | Out-Null`);
			fs.rmSync(out, { force: true });
			fs.rmSync(script, { force: true });
		}
	};
}

/**
 * Starts a program with this administrator's rights and another process as its parent, as Windows' prompt
 * starts the raised program for the account that asked; its exit code.
 */
function startedUnder(parent: number, program: string, args: string[]): number {
	const out = ps(
		[
			"$ErrorActionPreference = 'Stop'",
			"Add-Type -TypeDefinition @'",
			'using System;',
			'using System.ComponentModel;',
			'using System.Diagnostics;',
			'using System.Runtime.InteropServices;',
			'public static class E2eStartedUnder {',
			'  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)] struct StartupInfo { public int cb; public string reserved, desktop, title; public int x, y, xSize, ySize, xChars, yChars, fill, flags; public short show, reserved2; public IntPtr reserved3, stdIn, stdOut, stdErr; }',
			'  [StructLayout(LayoutKind.Sequential)] struct StartupInfoEx { public StartupInfo info; public IntPtr attributes; }',
			'  [StructLayout(LayoutKind.Sequential)] struct ProcessInfo { public IntPtr process, thread; public int pid, tid; }',
			'  [DllImport("kernel32.dll", SetLastError = true)] static extern bool InitializeProcThreadAttributeList(IntPtr list, int count, int flags, ref IntPtr size);',
			'  [DllImport("kernel32.dll", SetLastError = true)] static extern bool UpdateProcThreadAttribute(IntPtr list, uint flags, IntPtr attribute, IntPtr value, IntPtr size, IntPtr previous, IntPtr returned);',
			'  [DllImport("kernel32.dll", SetLastError = true)] static extern IntPtr OpenProcess(uint access, bool inherit, int pid);',
			'  [DllImport("kernel32.dll")] static extern IntPtr GetCurrentProcess();',
			'  [DllImport("kernel32.dll")] static extern uint WaitForSingleObject(IntPtr handle, uint ms);',
			'  [DllImport("kernel32.dll")] static extern bool GetExitCodeProcess(IntPtr handle, out uint code);',
			'  [DllImport("advapi32.dll", SetLastError = true)] static extern bool OpenProcessToken(IntPtr process, uint access, out IntPtr token);',
			'  [DllImport("advapi32.dll", SetLastError = true)] static extern bool DuplicateTokenEx(IntPtr token, uint access, IntPtr attributes, int level, int type, out IntPtr copy);',
			'  [DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)] static extern bool CreateProcessAsUser(IntPtr token, string app, string line, IntPtr pa, IntPtr ta, bool inherit, uint flags, IntPtr env, string dir, ref StartupInfoEx info, out ProcessInfo pi);',
			'  public static uint Run(int parent, string app, string line) {',
			'    Process.EnterDebugMode();',
			'    IntPtr p = OpenProcess(0x0080, false, parent);',
			'    if (p == IntPtr.Zero) throw new Win32Exception();',
			'    IntPtr own, copy;',
			'    if (!OpenProcessToken(GetCurrentProcess(), 0x000B, out own) || !DuplicateTokenEx(own, 0x02000000, IntPtr.Zero, 2, 1, out copy)) throw new Win32Exception();',
			'    IntPtr size = IntPtr.Zero;',
			'    InitializeProcThreadAttributeList(IntPtr.Zero, 1, 0, ref size);',
			'    IntPtr list = Marshal.AllocHGlobal(size);',
			'    if (!InitializeProcThreadAttributeList(list, 1, 0, ref size)) throw new Win32Exception();',
			'    IntPtr value = Marshal.AllocHGlobal(IntPtr.Size);',
			'    Marshal.WriteIntPtr(value, p);',
			'    if (!UpdateProcThreadAttribute(list, 0, (IntPtr)0x00020000, value, (IntPtr)IntPtr.Size, IntPtr.Zero, IntPtr.Zero)) throw new Win32Exception();',
			'    StartupInfoEx info = new StartupInfoEx();',
			'    info.info.cb = Marshal.SizeOf(typeof(StartupInfoEx));',
			'    info.attributes = list;',
			'    ProcessInfo pi;',
			'    if (!CreateProcessAsUser(copy, app, line, IntPtr.Zero, IntPtr.Zero, false, 0x00080000 | 0x08000000, IntPtr.Zero, null, ref info, out pi)) throw new Win32Exception();',
			'    WaitForSingleObject(pi.process, 120000);',
			'    uint code;',
			'    GetExitCodeProcess(pi.process, out code);',
			'    return code;',
			'  }',
			'}',
			"'@",
			`[E2eStartedUnder]::Run(${parent}, '${program}', '"${program}" ${args.join(' ')}')`
		].join('\n')
	);
	return Number(out.trim().split(/\r?\n/).pop());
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
		const led = spawnSync(program, ['add', '--dir', dir, '--account', 'faxstd'], { encoding: 'utf8' });
		console.log('Windows setup with a junction (expected refusal):', led.stdout, led.stderr);
		// Refused; the app gets the code it says in the person's words, the program's log says why (P146b (3))
		expect(led.stdout).toContain('"message":"step"');
		expect(led.stdout).not.toContain('not a plain folder');
		expect(led.stderr).toContain('not a plain folder');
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
		// The printer's name in the account's own state file is one of its two names, or the administrator's
		// step refuses before any change (P146c (1))
		const stateFile = path.join(dir, 'state.json');
		const stateBefore = fs.readFileSync(stateFile, 'utf8');
		const marker = 'C:\\Users\\Public\\neopbx-queue-marker.txt';
		fs.writeFileSync(
			stateFile,
			JSON.stringify({ ...JSON.parse(stateBefore), queue: `NeoPBX Fax\u2019; New-Item -ItemType File '${marker}'; \u2019` })
		);
		const odd = spawnSync(program, ['add', '--dir', dir, '--account', 'faxstd'], { encoding: 'utf8' });
		console.log(`a queue name that is not the printer's: exit ${odd.status}\n${odd.stdout}\n${odd.stderr}`);
		expect(odd.status).toBe(3);
		expect(odd.stdout).toContain('"message":"step"');
		expect(odd.stderr).toContain("the queue name is not one of the printer's two names");
		expect(printers()).not.toContain('NeoPBX Fax (faxstd)');
		expect(fs.existsSync(marker)).toBe(false);
		fs.writeFileSync(stateFile, stateBefore);
		// The administrator's step acts for another account only when an administrator's program asks: started
		// from a program without the administrators' rights, it refuses before anything else
		const stdSid = ps("(New-Object System.Security.Principal.NTAccount('faxstd')).Translate([System.Security.Principal.SecurityIdentifier]).Value").trim();
		const askOut = path.join('C:\\Users\\Public', 'neopbx-asker.txt');
		const askCmd = path.join('C:\\Users\\Public', 'neopbx-asker.cmd');
		fs.rmSync(askOut, { force: true });
		fs.writeFileSync(askCmd, `@"${program}" admin-step remove --sid ${stdSid} > "${askOut}" 2>&1\r\n@echo exit %ERRORLEVEL% >> "${askOut}"\r\n`);
		execFileSync('runas', ['/trustlevel:0x20000', askCmd], { stdio: 'ignore' });
		await expect.poll(() => (fs.existsSync(askOut) ? fs.readFileSync(askOut, 'utf8') : ''), { timeout: 60_000 }).toContain('exit ');
		const asked = fs.readFileSync(askOut, 'utf8');
		console.log(`the step for another account, asked without the rights: ${asked}`);
		expect(asked).toContain('the step acts only for the account that asked, or for an administrator');
		expect(asked).toContain('exit 6');
		// Asked by this administrator's own program, it goes on (nothing to remove yet)
		const byAdmin = spawnSync(program, ['admin-step', 'remove', '--sid', stdSid], { encoding: 'utf8' });
		expect(byAdmin.status, byAdmin.stderr).toBe(0);
		// The step reads the account of the program that started it, not its own: started with this
		// administrator's rights from the account's program, as Windows' prompt does for the account that asked,
		// it acts for that account only
		const parent = await accountProcess('faxstd', pw);
		try {
			const forOther = startedUnder(parent.pid, program, ['admin-step', 'remove', '--sid', 'S-1-5-21-1000000001-1000000002-1000000003-1999']);
			const forItself = startedUnder(parent.pid, program, ['admin-step', 'remove', '--sid', stdSid]);
			console.log(`the raised step from the account's program: for another account ${forOther}, for the account ${forItself}`);
			expect(forOther).toBe(6);
			expect(forItself).toBe(0);
		} finally {
			parent.end();
		}
		// The administrator's set-up for the account writes nothing in the account's folders, whoever owns them
		// and whatever is on the way; the account's own app keeps its state
		const nothingIn = (folder: string) => {
			const found: string[] = [];
			const walk = (d: string) => {
				for (const e of fs.readdirSync(d, { withFileTypes: true })) {
					const p = path.join(d, e.name);
					found.push(`${p} ${fs.statSync(p).mtimeMs}`);
					if (e.isDirectory()) walk(p);
				}
			};
			walk(folder);
			return found.sort().join('\n');
		};
		// A folder that is not there yet: not made
		const missingRoot = path.join(appData, 'NeoPBX-new');
		const unmade = spawnSync(program, ['add', '--dir', path.join(missingRoot, 'fax-printer'), '--account', 'faxstd'], { encoding: 'utf8' });
		console.log(`set up for a folder not there yet: exit ${unmade.status}\n${unmade.stdout}\n${unmade.stderr}`);
		expect(fs.existsSync(missingRoot)).toBe(false);
		// A junction where its printer folder is, and one in a folder above it
		const planted = 'C:\\neopbx-planted';
		const above = path.dirname(dir);
		for (const [at, target, inside] of <[string, string, string][]>[
			[dir, planted, planted],
			[above, planted, path.join(planted, 'fax-printer')]
		]) {
			fs.mkdirSync(inside, { recursive: true });
			fs.writeFileSync(path.join(inside, 'state.json'), stateBefore);
			fs.writeFileSync(path.join(planted, 'keep.txt'), "the administrator's file");
			const seen = nothingIn(planted);
			fs.renameSync(at, `${at}.real`);
			try {
				ps(`cmd /c mklink /J "${at}" "${target}"`);
				const through = spawnSync(program, ['add', '--dir', dir, '--account', 'faxstd'], { encoding: 'utf8' });
				console.log(`set up through a junction at ${at}: exit ${through.status}\n${through.stdout}\n${through.stderr}`);
				expect(through.stderr).toContain("another account's folder: nothing is written there");
				expect(nothingIn(planted)).toBe(seen);
			} finally {
				ps(`cmd /c rmdir "${at}"`);
				fs.renameSync(`${at}.real`, at);
				fs.rmSync(planted, { recursive: true, force: true });
			}
		}
		// A folder the administrators own (an administrator made it): the account's all the same
		const setOwner = (folder: string, who: string) => ps(`& (Join-Path $env:SystemRoot 'System32\\icacls.exe') '${folder}' /setowner ${who} | Out-Null`);
		setOwner(dir, '*S-1-5-32-544');
		const stateNow = fs.readFileSync(stateFile, 'utf8');
		// What the admin prompt does: an administrator sets it up for the account
		const admin = execFileSync(program, ['add', '--dir', dir, '--account', 'faxstd'], { encoding: 'utf8' });
		console.log('Windows setup after restoring the plain folder:', admin);
		expect(admin).toContain('"state":"ready"');
		expect(fs.readFileSync(stateFile, 'utf8')).toBe(stateNow);
		expect(fs.existsSync(`${stateFile}.tmp`)).toBe(false);
		// The first account's printer has the plain name: the administrator's step names this one after the account
		expect(admin).toContain('"name":"NeoPBX Fax (faxstd)"');
		expect(printers()).toContain(path.join(ownSpool(), 'printout.pdf'));
		expect(printers()).toContain(path.join(spoolDir, 'printout.pdf'));
		const name = printers().split('\n').find((l) => l.includes(spoolDir))!.split(' | ')[0]!.trim();
		// Only the account prints to it (P146): this elevated administrator is refused too
		const asAdmin = adminPrint(name);
		console.log(`an administrator's print: ${asAdmin}`);
		expect(asAdmin).toMatch(/^refused/);
		// The removal acts for the account that runs it: on the account's folder an administrator's changes
		// nothing, also with a junction where the account's local folder is
		const localRoot = path.join(localData, 'NeoPBX');
		const beyond = 'C:\\neopbx-marker';
		fs.mkdirSync(path.join(beyond, 'fax-printer', 'spool'), { recursive: true });
		fs.mkdirSync(path.join(beyond, 'fax-printer', 'taken'), { recursive: true });
		fs.writeFileSync(path.join(beyond, 'fax-printer', 'spool', 'keep.txt'), "the administrator's file");
		fs.writeFileSync(path.join(beyond, 'fax-printer', 'taken', 'keep.txt'), "the administrator's file");
		const markerSeen = nothingIn(beyond);
		fs.renameSync(localRoot, `${localRoot}.real`);
		try {
			ps(`cmd /c mklink /J "${localRoot}" "${beyond}"`);
			for (const flags of [[], ['--admin']]) {
				const result = spawnSync(program, ['remove', '--dir', dir, ...flags], { encoding: 'utf8' });
				console.log(`an administrator's removal on the account's folder ${flags.join(' ')}: exit ${result.status}\n${result.stdout}\n${result.stderr}`);
				expect(result.status).toBe(2);
				expect(result.stderr).toContain("the folder is not in this account's own folders");
				expect(nothingIn(beyond)).toBe(markerSeen);
				expect(fs.readFileSync(stateFile, 'utf8')).toBe(stateNow);
				expect(printers()).toContain(name);
				expect(printers()).toContain(path.join(ownSpool(), 'printout.pdf'));
			}
		} finally {
			ps(`cmd /c rmdir "${localRoot}"`);
			fs.renameSync(`${localRoot}.real`, localRoot);
			fs.rmSync(beyond, { recursive: true, force: true });
		}
		setOwner(dir, 'faxstd');
		// The administrator's set-up wrote nothing into the account's folder: the account's own app keeps the
		// printer's state at its next start, which finds the printer ready without a prompt
		const next = await asAccount('faxstd', pw, `& '${program}' add --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
		console.log(`the account's next start: ${next}`);
		expect(next).toContain('"state":"ready"');
		expect(next).toContain('exit 0');
		expect(JSON.parse(fs.readFileSync(stateFile, 'utf8'))).toMatchObject({ registered: true });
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
		const wake = await asAccount('faxstd', pw, String.raw`
$ErrorActionPreference = 'Stop'
$protocol = 'HKCU:\Software\Classes\neopbx-fax'
$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$handler = '${dir}\open.ps1'
$marker = '${dir}\opened.txt'
Remove-Item -LiteralPath '${file}'
Set-Content -LiteralPath $handler -Value 'Set-Content -LiteralPath (Join-Path $PSScriptRoot "opened.txt") -Value $args[0]'
New-Item -Path "$protocol\shell\open\command" -Force | Out-Null
Set-Item -Path $protocol -Value 'URL:NeoPBX Fax'
New-ItemProperty -Path $protocol -Name 'URL Protocol' -Value '' -PropertyType String -Force | Out-Null
Set-Item -Path "$protocol\shell\open\command" -Value ('"' + $PSHOME + '\powershell.exe" -NoProfile -File "' + $handler + '" "%1"')
try {
  & '${program}' background on --dir '${dir}' | Write-Output
  if ($LASTEXITCODE -ne 0) { throw 'background on failed' }
  # The app makes and removes the entry that starts the printer at sign-in (#3060), and this account has none open
  if ((Get-Item -LiteralPath $run).GetValue('NeoPBX Fax')) { throw 'the program made a sign-in entry of its own' }
  'Waiting for the desktop app' | Out-Printer -Name '${name}'
  for ($attempt = 0; $attempt -lt 90 -and !(Test-Path $marker); $attempt++) { Start-Sleep 1 }
  'opened: ' + (Get-Content -LiteralPath $marker)
  $waiting = @(Get-PrintJob -PrinterName '${name}')
  if ($waiting.Count -ne 1) { throw 'job did not wait for the app' }
} finally {
  & '${program}' background off --dir '${dir}' | Write-Output
  Remove-Item -Recurse -Force -LiteralPath $protocol
}
# Get-ItemPropertyValue stops the script on a missing value whatever -ErrorAction says: the key's own GetValue does not
if ((Get-Item -LiteralPath $run).GetValue('NeoPBX Fax')) { throw 'sign-in entry stayed' }
'background stopped'
`);
		expect(wake).toContain('opened: neopbx-fax://printouts');
		expect(wake).toContain('"background":"off"');
		expect(wake).toContain('background stopped');
		// The job that waited goes, deleted by its own account through winspool as the program does: the
		// account's descriptor leaves administrators no right to print, which CIM's Remove-PrintJob needs,
		// and CIM refuses a standard account
		const deleted = await asAccount('faxstd', pw, ownJobs(name, true));
		console.log(deleted);
		expect(deleted).toContain('deleted 1');
		// And takes it out with its own rights, as at sign-out and on uninstalling
		const removed = await asAccount('faxstd', pw, `& '${program}' remove --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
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
		fs.rmSync(path.dirname(old), { recursive: true, force: true, maxRetries: 20, retryDelay: 500 });
		console.log(await asAccount('faxold', pw, `'Waits through the move' | Out-Printer -Name '${name}'; 'printed'`));
		// Counted by the account: its descriptor leaves administrators no right to read the queue
		await expect
			.poll(async () => (await asAccount('faxold', pw, ownJobs(name, false))).match(/jobs (\d+)/)?.[1], { timeout: 90_000 })
			.toBe('1');
		console.log(await asAccount('faxold', pw, `New-Item -ItemType Directory -Force -Path '${path.dirname(local)}' | Out-Null; 'made'`));
		// A printer from before that lets another account print as well is not the account's: the
		// administrator's step repairs it in place (P146b), with the account's descriptor and its queue,
		// moved to the local folder, one printer
		const account = `O:BAG:SYD:(A;;LCSWSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)(A;;LCSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRCSD;;;${sid})(A;CIIO;GX;;;${sid})(A;OIIO;RPWPSDRC;;;${sid})(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)`;
		setPrinterAccess(name, account + '(A;;SWRC;;;BU)');
		const moved = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
		console.log(moved);
		expect(moved).toContain('"state":"ready"');
		expect(moved).not.toContain('"move":true');
		expect(printers().split(/\r?\n/).filter((l) => l.trim().startsWith(name))).toHaveLength(1);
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
		// its last line left with Windows' default, which lets every account print: it needs setting up again
		// by an administrator (P146b), and the administrator's step puts the account's descriptor back
		const windowsDefault =
			'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRC;;;WD)(A;CIIO;GX;;;WD)(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)(A;;LCSWDTSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)';
		for (const cut of [account + '(A;;LCSWSDRCWDWO;;;BA)', windowsDefault]) {
			setPrinterAccess(name, cut);
			const own = await asAccount('faxold', pw, `& '${program}' add --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
			console.log(own);
			expect(own).not.toContain('"state":"ready"');
			expect(own).toContain('"state":"set-up-again"');
			const fixed = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
			console.log(fixed);
			expect(fixed).toContain('"state":"ready"');
			expect(adminPrint(name)).toMatch(/^refused/);
		}
		// P146b: a printer from before on the account's earlier file that other accounts may print to. The
		// account's own program says it needs setting up again; the administrator's step repairs it in place:
		// moved, the account's job kept, another account's print taken out, one printer
		setPrinterAccess(name, account + '(A;;LCSWSDRCWDWO;;;BA)');
		// The repair may have taken the old port away once the spooler let go of it, and Windows adds a port
		// only where its folder is: the folder comes back for that moment
		fs.mkdirSync(path.dirname(old), { recursive: true });
		ps(`if (-not (Get-PrinterPort -Name '${old}' -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name '${old}' }; Set-Printer -Name '${name}' -PortName '${old}'`);
		setPrinterAccess(name, account + '(A;;SWRC;;;BU)');
		// No folder from before: both jobs wait in the queue
		fs.rmSync(path.dirname(old), { recursive: true, force: true, maxRetries: 20, retryDelay: 500 });
		console.log(await asAccount('faxold', pw, `'The account waits' | Out-Printer -Name '${name}'; 'printed'`));
		ps(`'Another account prints' | Out-Printer -Name '${name}'`);
		const jobs = async () => (await asAccount('faxold', pw, ownJobs(name, false))).match(/jobs (\d+)/)?.[1];
		await expect.poll(jobs, { timeout: 90_000 }).toBe('2');
		const sharedOwn = await asAccount('faxold', pw, `& '${program}' add --dir '${dir}' | Write-Output; 'exit ' + $LASTEXITCODE`);
		console.log(sharedOwn);
		expect(sharedOwn).toContain('"state":"set-up-again"');
		// The account's own step made the local folder, where the repaired printer would print at once: the
		// account's job is paused, to be counted after the repair, and resumed then
		fs.rmSync(local, { force: true });
		expect(await asAccount('faxold', pw, ownJobs(name, false, 'pause'))).toMatch(/pause 2/);
		// P146c (2): a second account keeps printing while the repair runs; none of its prints may stay in
		// the queue, where it would count as the account's
		ps(
			[
				`New-LocalUser -Name faxsec -Password (ConvertTo-SecureString '${pw}' -AsPlainText -Force) -PasswordNeverExpires | Out-Null`,
				"Add-LocalGroupMember -Group 'Users' -Member faxsec -ErrorAction SilentlyContinue",
				"Add-LocalGroupMember -Group 'Performance Log Users' -Member faxsec"
			].join('\n')
		);
		const printing = asAccount(
			'faxsec',
			pw,
			[
				'$ok = 0; $no = 0; $end = (Get-Date).AddSeconds(30)',
				`while ((Get-Date) -lt $end) { try { 'During the repair' | Out-Printer -Name '${name}' -ErrorAction Stop; $ok++ } catch { $no++ }; Start-Sleep -Milliseconds 300 }`,
				'"printed $ok refused $no"'
			].join('\n')
		);
		// The second account's first prints are in before the repair starts
		await expect
			.poll(async () => Number((await asAccount('faxold', pw, ownJobs(name, false))).match(/jobs (\d+)/)?.[1] ?? 0), { timeout: 60_000 })
			.toBeGreaterThan(2);
		// A printer from before may have another owner, who could change its access list whatever it says:
		// the repair makes the administrators its owner again
		expect(printerOwner(name, sid)).toBe(sid);
		const repaired = execFileSync(program, ['add', '--dir', dir, '--account', 'faxold'], { encoding: 'utf8' });
		console.log(repaired);
		expect(printerOwner(name)).toBe('S-1-5-32-544');
		const during = await printing;
		console.log(`the second account during the repair: ${during}`);
		expect(Number(during.match(/refused (\d+)/)?.[1] ?? 0)).toBeGreaterThan(0);
		expect(repaired).toContain('"state":"ready"');
		expect(printers()).toContain(local);
		expect(printers()).not.toContain(old);
		expect(printers().split(/\r?\n/).filter((l) => l.trim().startsWith(name))).toHaveLength(1);
		expect(await jobs()).toBe('1');
		expect(adminPrint(name)).toMatch(/^refused/);
		console.log(await asAccount('faxold', pw, ownJobs(name, false, 'resume')));
		await expect.poll(() => fs.existsSync(local), { timeout: 180_000 }).toBe(true);
		await expect.poll(jobs, { timeout: 90_000 }).toBe('0');
	} finally {
		removeTestPrinters('NeoPBX Fax (faxold)*');
		ps('Remove-LocalUser -Name faxold -ErrorAction SilentlyContinue');
		ps('Remove-LocalUser -Name faxsec -ErrorAction SilentlyContinue');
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
	// The printer at sign-in goes with it: the entry once the program has ended
	await expect.poll(agent, { timeout: 60_000 }).toBeNull();
	await expect.poll(startsAtSignIn, { timeout: 30_000 }).toBe(false);
	fake.state.signedIn = true;
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
	const background = !elevatedWindows();
	await expect.poll(async () => !!(await agent()), { timeout: 60_000 }).toBe(background);
	expect(startsAtSignIn()).toBe(background);
});

test("the elevated step removes the account's own printer", async () => {
	test.setTimeout(300_000);
	test.skip(!win, 'Windows only');
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	const dir = path.join(userData(), 'fax-printer');
	// Remove the printer in Settings when the account's own rights do not do it: the elevated step takes out
	// the account's printer by its port, also one other accounts may print to (P146b (4)): here Windows'
	// default descriptor, which gives the account no right of its own to delete it
	if (win) {
		setPrinterAccess(
			'NeoPBX Fax',
			'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRC;;;WD)(A;CIIO;GX;;;WD)(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)(A;;LCSWDTSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)'
		);
	}
	const removed = spawnSync(program, ['remove', '--dir', dir, '--admin'], { encoding: 'utf8' });
	console.log(`remove: exit ${removed.status}\n${removed.stdout}\n${removed.stderr}`);
	expect(removed.status).toBe(0);
	// The runner's program has the rights already: the step runs in it, with no prompt
	expect(removed.stderr).toContain("the administrator's step runs in this program, which has the rights");
	expect(removed.stdout).toContain('"state":"off"');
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

test("the remove through Windows' prompt: the raised step gets its arguments, removes the printer and answers with its code", async () => {
	test.setTimeout(300_000);
	test.skip(!win, 'Windows only');
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	const dir = path.join(userData(), 'fax-printer');
	// The prompt's way from the runner's program, which has the rights (NEOPBX_FAX_PRINTER_ASK_WINDOWS): the
	// runner gives no administrator a limited token with a full one linked, so Windows raising such a token
	// (a person's UAC prompt) is Windows' own part and not played here; the step's arguments on the command
	// line, its exit code and its words over the pipe are
	setPrinterAccess(
		'NeoPBX Fax',
		'O:BAG:SYD:(A;;LCSWSDRCWDWO;;;BA)(A;OIIO;RPWPSDRCWDWO;;;BA)(A;OIIO;GA;;;CO)(A;OIIO;GA;;;AC)(A;;SWRC;;;WD)(A;CIIO;GX;;;WD)(A;;SWRC;;;AC)(A;CIIO;GX;;;AC)(A;;LCSWDTSDRCWDWO;;;SY)(A;OIIO;RPWPSDRCWDWO;;;SY)'
	);
	const removed = spawnSync(program, ['remove', '--dir', dir, '--admin'], {
		encoding: 'utf8',
		env: { ...process.env, NEOPBX_FAX_PRINTER_ASK_WINDOWS: '1' }
	});
	const said = `${removed.stdout}${removed.stderr}`;
	console.log(`remove through the prompt: exit ${removed.status}\n${said}`);
	expect(said).toContain('"state":"off"');
	expect(said).toContain("asking Windows for an administrator's rights for the step");
	await expect.poll(hasPrinter, { timeout: 60_000 }).toBe(false);
	fake.state.signedIn = false;
	await reloadSystem();
	await new Promise((r) => setTimeout(r, 5000));
	fake.state.signedIn = true;
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
	await expect.poll(() => fs.existsSync(path.join(dir, 'state.json')), { timeout: 60_000 }).toBe(true);
});

test("both of the printer's names taken by other printers: said as such, through Windows' prompt and from an elevated program", async () => {
	test.setTimeout(300_000);
	test.skip(!win, 'Windows only');
	const program = path.join(path.dirname(exe), 'resources', 'fax-printer', 'neopbx-fax-printer.exe');
	const dir = path.join(userData(), 'fax-printer');
	// Signed out, the app takes its printer away and leaves the names to others
	fake.state.signedIn = false;
	await reloadSystem();
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(false);
	const folder = 'C:\\neopbx-taken';
	const taken = [`NeoPBX Fax`, `NeoPBX Fax (${process.env.USERNAME})`];
	fs.mkdirSync(folder, { recursive: true });
	try {
		ps(
			taken
				.map((name, i) => {
					const port = path.join(folder, `${i}.pdf`);
					return `Add-PrinterPort -Name '${port}'; Add-Printer -Name '${name}' -DriverName 'Microsoft Print To PDF' -PortName '${port}'`;
				})
				.join('\n')
		);
		// From a program that has the rights: the step runs in it and refuses with its own code (P146c (3))
		const direct = spawnSync(program, ['add', '--dir', dir, '--admin'], { encoding: 'utf8' });
		console.log(`both names taken, elevated: exit ${direct.status}\n${direct.stdout}\n${direct.stderr}`);
		expect(direct.stdout).toContain('"message":"name_taken"');
		expect(direct.stderr).toContain("the administrator's step runs in this program, which has the rights");
		// Through Windows' prompt: the raised step's own exit code, not "wrong profile"
		const viaPrompt = spawnSync(program, ['add', '--dir', dir, '--admin'], {
			encoding: 'utf8',
			env: { ...process.env, NEOPBX_FAX_PRINTER_ASK_WINDOWS: '1' }
		});
		const prompted = `${viaPrompt.stdout}${viaPrompt.stderr}`;
		console.log(`both names taken, through the prompt: ${prompted}`);
		expect(prompted).toContain('"message":"name_taken"');
		expect(prompted).not.toContain('profile_mismatch');
		expect(prompted).toContain("asking Windows for an administrator's rights for the step");
		// The other printers stay as they were
		for (const [i, name] of taken.entries()) expect(printers()).toContain(`${name} | ${path.join(folder, `${i}.pdf`)}`);
	} finally {
		ps(taken.map((name) => `Remove-Printer -Name '${name}' -ErrorAction SilentlyContinue`).join('\n'));
		// The spooler lets go of a port a moment after its printer: tried for a few seconds, and a port left
		// behind fails nothing (it names a folder that goes next)
		ps(
			[
				`foreach ($p in @(Get-PrinterPort | Where-Object { $_.Name -like '${folder}*' })) {`,
				'  for ($i = 0; $i -lt 20; $i++) { try { Remove-PrinterPort -Name $p.Name -ErrorAction Stop; break } catch { Start-Sleep -Milliseconds 500 } }',
				'}'
			].join('\n')
		);
		fs.rmSync(folder, { recursive: true, force: true, maxRetries: 20, retryDelay: 500 });
		fake.state.signedIn = true;
		await reloadSystem();
	}
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(true);
});

test('macOS: an app moved to the Bin keeps its printer at the next start, and takes it with its sign-in entry once it was gone for 14 days', async () => {
	test.skip(win, 'Windows has an uninstaller (the next test)');
	await browser.close().catch(() => undefined);
	endApp();
	await new Promise((r) => setTimeout(r, 3000));
	await expect.poll(async () => !!(await agent()), { timeout: 60_000 }).toBe(true);
	const queue = ourQueue();
	expect(queue).not.toBe('');
	// Nothing waits in the queue that would have the printer at sign-in open the app meanwhile
	execFileSync('cancel', ['-a', queue]);
	const bundle = exe.slice(0, exe.indexOf('.app/') + 4);
	const binned = path.join(os.homedir(), '.Trash', path.basename(bundle));
	execFileSync('mv', [bundle, binned]);
	const missing = path.join(userData(), 'fax-printer', 'agent', 'app-missing');
	try {
		// launchd starts it again, as at the next sign-in: missing at one start, the app is not gone (P149)
		execFileSync('launchctl', ['kickstart', '-k', `gui/${process.getuid!()}/org.neopbx.fax-printer`]);
		await expect.poll(() => fs.existsSync(missing), { timeout: 60_000 }).toBe(true);
		await expect.poll(async () => !!(await agent()), { timeout: 30_000 }).toBe(true);
		expect(printers()).toContain(`device for ${queue}:`);
		expect(startsAtSignIn()).toBe(true);
		// Starts found it missing on 13 days before: the next start, the 14th day, takes the printer out
		const days = Array.from({ length: 13 }, (_, i) => new Date(Date.now() - (i + 1) * 24 * 3600_000).toLocaleDateString('en-CA'));
		fs.writeFileSync(missing, days.join('\n') + '\n');
		execFileSync('launchctl', ['kickstart', '-k', `gui/${process.getuid!()}/org.neopbx.fax-printer`]);
		await expect.poll(() => printers().includes(`device for ${queue}:`), { timeout: 120_000 }).toBe(false);
		await expect.poll(startsAtSignIn, { timeout: 30_000 }).toBe(false);
		await expect.poll(agent, { timeout: 30_000 }).toBeNull();
		// The copy and the note of the app's place are gone. Launch Services may open the app from the Bin
		// meanwhile (a print that waited), and that app writes its own folder again: never the place it left
		const copy = path.join(userData(), 'fax-printer', 'agent');
		const noted = fs.existsSync(path.join(copy, 'app')) ? fs.readFileSync(path.join(copy, 'app'), 'utf8') : '';
		process.stderr.write(`after the program left: ${fs.existsSync(copy) ? fs.readdirSync(copy).join(', ') : 'no copy'}; app noted: ${noted || '-'}\n`);
		expect(noted.startsWith(bundle + '/')).toBe(false);
	} finally {
		execFileSync('mv', [binned, bundle]);
	}
});

test('uninstalling removes the printer, also while the printer at sign-in holds a printout', async () => {
	test.skip(!win, 'a macOS app is removed by dragging it to the Bin, with no step of its own (docs/desktop-fax.md)');
	test.setTimeout(420_000);
	await browser.close().catch(() => undefined);
	endApp();
	await new Promise((r) => setTimeout(r, 3000));
	const background = !elevatedWindows();
	const held = background ? (await agent())?.pid : undefined;
	if (background) {
		// Printed with the app closed: the printer at sign-in takes it and holds it (#1566)
		const f = path.join(work, 'held-at-uninstall.txt');
		fs.writeFileSync(f, ['Printed before NeoPBX was removed', '', 'Line 1'].join('\r\n'));
		printText(f);
		await expect.poll(agentPrintouts, { timeout: 240_000 }).toBe(1);
	}
	const uninstaller = path.join(path.dirname(exe), 'Uninstall NeoPBX.exe');
	execFileSync(uninstaller, ['/S'], { stdio: 'ignore' });
	await expect.poll(hasPrinter, { timeout: 120_000 }).toBe(false);
	await expect.poll(agent, { timeout: 60_000 }).toBeNull();
	await expect.poll(startsAtSignIn, { timeout: 30_000 }).toBe(false);
	if (held) {
		// The program ended with its printout: the person removed the app
		const alive = () => {
			try {
				process.kill(held, 0);
				return true;
			} catch {
				return false;
			}
		};
		await expect.poll(alive, { timeout: 30_000 }).toBe(false);
	}
});
