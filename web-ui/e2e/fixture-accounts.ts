/**
 * The fixture server's answers for the people pages (People, Departments,
 * Roles, API tokens, Audit log, Your account, Settings): the answers in
 * tests/fixtures/accounts (and tests/fixtures/settings for the settings
 * tabs and the Asterisk page), recorded from a real server with invented
 * people and checked against openapi.json by the api-fixtures tests.
 *
 * Reads answer their fixture. Writes answer the fixture of what the server
 * sends back and change nothing. Four writes need a step-up, as on the
 * server: removing a second factor, a password link for someone, a new API
 * token and saving the sign-in settings answer 403 step_up_required until POST /api/auth/step-up took the password
 * "correct horse"; the step-up is kept in a cookie, so each browser
 * context starts without one.
 */
import fs from 'node:fs';
import type http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'tests', 'fixtures', 'accounts');

/** The password the fixture step-up takes */
export const STEP_UP_PASSWORD = 'correct horse';

const read = (name: string): unknown => JSON.parse(fs.readFileSync(path.join(DIR, `${name}.json`), 'utf8'));

type Route = [method: string, pattern: RegExp, answer: string | null, status?: number];

/** method, path, fixture (null: { success: true }), status */
const ROUTES: Route[] = [
	['GET', /^\/api\/people$/, 'people'],
	['GET', /^\/api\/people\/\d+$/, 'person'],
	['POST', /^\/api\/people$/, 'person-created', 201],
	// What a person's page loads beside the person (the forwarding and statuses here, voicemail and calling)
	['GET', /^\/api\/extensions\/\d+$/, 'extension'],
	['GET', /^\/api\/extensions\/\d+\/forwarding$/, 'forwarding'],
	['PATCH', /^\/api\/extensions\/\d+\/forwarding$/, 'forwarding'],
	['GET', /^\/api\/extensions\/\d+\/forwarding\/targets$/, 'forward-targets'],
	['GET', /^\/api\/statuses$/, 'statuses'],
	['GET', /^\/api\/voicemail\/boxes$/, '../voicemail/boxes'],
	['GET', /^\/api\/voicemail\/boxes\/\d+$/, '../voicemail/box'],
	['PATCH', /^\/api\/voicemail\/boxes\/\d+$/, '../voicemail/box'],
	['GET', /^\/api\/dids$/, '../calling/dids'],
	['GET', /^\/api\/users$/, 'users'],
	['POST', /^\/api\/users$/, 'user-created', 201],
	['GET', /^\/api\/users\/\d+$/, 'user'],
	['PATCH', /^\/api\/users\/\d+$/, 'user'],
	['DELETE', /^\/api\/users\/\d+$/, null],
	['POST', /^\/api\/users\/\d+\/(disable|enable)$/, 'user'],
	['PUT', /^\/api\/users\/\d+\/system-role$/, 'user'],
	['PUT', /^\/api\/users\/\d+\/sign-in-source$/, 'user'],
	['POST', /^\/api\/users\/\d+\/password-link$/, 'password-link', 201],
	['GET', /^\/api\/users\/\d+\/app-invitations$/, 'app-invitations'],
	['POST', /^\/api\/users\/\d+\/app-invitations$/, 'app-invitation-created', 201],
	['DELETE', /^\/api\/users\/\d+\/app-invitations\/\d+$/, null],
	['GET', /^\/api\/users\/\d+\/passkeys$/, 'user-passkeys'],
	['DELETE', /^\/api\/users\/\d+\/passkeys\/\d+$/, null],
	['GET', /^\/api\/users\/\d+\/sessions$/, 'user-sessions'],
	['DELETE', /^\/api\/users\/\d+\/sessions$/, 'ended'],
	['DELETE', /^\/api\/users\/\d+\/sessions\/\d+$/, null],
	['GET', /^\/api\/users\/\d+\/app-sessions$/, 'me-app-sessions'],
	['DELETE', /^\/api\/users\/\d+\/app-sessions\/[^/]+$/, null],
	['GET', /^\/api\/users\/\d+\/panel-access$/, 'user-panel-access'],
	['PUT', /^\/api\/users\/\d+\/panel-access$/, 'user-panel-access'],
	['GET', /^\/api\/departments$/, 'departments'],
	['POST', /^\/api\/departments$/, 'department', 201],
	['GET', /^\/api\/departments\/\d+$/, 'department'],
	['PATCH', /^\/api\/departments\/\d+$/, 'department'],
	['DELETE', /^\/api\/departments\/\d+$/, null],
	['GET', /^\/api\/departments\/\d+\/members$/, 'members'],
	// The prompt sets a department's, a person's and an extension's sheet offers
	['GET', /^\/api\/prompts\/sets$/, 'prompt-sets'],
	['PUT', /^\/api\/departments\/\d+\/members\/\d+$/, 'member-set'],
	['DELETE', /^\/api\/departments\/\d+\/members\/\d+$/, 'member-removed'],
	// The presence rules on a department's page (tests/fixtures/presence)
	['GET', /^\/api\/departments\/\d+\/presence$/, '../presence/presence-rules'],
	['PATCH', /^\/api\/departments\/\d+\/presence$/, '../presence/presence-rules'],
	['GET', /^\/api\/roles$/, 'roles'],
	['POST', /^\/api\/roles$/, 'role-custom', 201],
	['GET', /^\/api\/roles\/night_shift$/, 'role-custom'],
	['GET', /^\/api\/roles\/[a-z_]+$/, 'role'],
	['PATCH', /^\/api\/roles\/[a-z_]+$/, 'role-custom'],
	['DELETE', /^\/api\/roles\/[a-z_]+$/, null],
	['PUT', /^\/api\/roles\/[a-z_]+\/permissions$/, 'role'],
	['GET', /^\/api\/roles\/[a-z_]+\/panel-access$/, 'role-panel-access'],
	['PUT', /^\/api\/roles\/[a-z_]+\/panel-access$/, 'role-panel-access'],
	['GET', /^\/api\/permissions$/, 'permissions'],
	['GET', /^\/api\/tokens$/, 'tokens'],
	['POST', /^\/api\/tokens$/, 'token-created', 201],
	['DELETE', /^\/api\/tokens\/[a-z0-9]+$/, null],
	['GET', /^\/api\/audit-log$/, 'audit'],
	['GET', /^\/api\/me$/, 'me'],
	['PATCH', /^\/api\/me$/, 'me'],
	['GET', /^\/api\/me\/sessions$/, 'me-sessions'],
	['GET', /^\/api\/me\/security-events$/, 'me-security-events'],
	['GET', /^\/api\/me\/app-sessions$/, 'me-app-sessions'],
	['GET', /^\/api\/me\/passkeys$/, 'passkeys'],
	['DELETE', /^\/api\/me\/sessions\/\d+$/, null],
	['DELETE', /^\/api\/me\/app-sessions\/[^/]+$/, null],
	['POST', /^\/api\/me\/second-factor\/totp$/, 'totp-start'],
	['GET', /^\/api\/settings\/accounts$/, 'account-settings'],
	['PATCH', /^\/api\/settings\/accounts$/, 'account-settings'],
	['GET', /^\/api\/settings\/oidc\/providers$/, '../identity/providers'],
	['GET', /^\/api\/settings\/oidc\/redirect-url$/, '../identity/redirect-url'],
	['GET', /^\/api\/settings\/ldap$/, '../identity/ldap'],
	['GET', /^\/api\/security\/status$/, '../security/status'],
	['GET', /^\/api\/security\/addresses$/, '../security/addresses'],
	['GET', /^\/api\/security\/settings$/, '../security/settings'],
	['GET', /^\/api\/security\/feeds$/, '../security/feeds'],
	['GET', /^\/api\/security\/events$/, '../security/events'],
	['GET', /^\/api\/security\/password-policy$/, '../security/password-policy'],
	['GET', /^\/api\/security\/call-limits$/, '../security/call-limits'],
	// The other parts of the Settings sections the people pages' tests open
	['GET', /^\/api\/lookup\/providers$/, '../lookup/providers'],
	['GET', /^\/api\/lookup\/templates$/, '../lookup/templates'],
	['GET', /^\/api\/lookup\/redirect-url$/, '../identity/redirect-url'],
	['GET', /^\/api\/lookup\/search\/providers$/, '../lookup/search-providers'],
	['GET', /^\/api\/calling\/countries$/, '../calling/countries'],
	['GET', /^\/api\/calling\/settings$/, '../calling/calling-settings'],
	['GET', /^\/api\/destinations$/, '../calling/destinations'],
	// The settings pages and the Asterisk page: tests/fixtures/settings
	['GET', /^\/api\/settings\/general$/, '../settings/general'],
	['PATCH', /^\/api\/settings\/general$/, '../settings/general'],
	['GET', /^\/api\/settings\/push-relay$/, '../settings/push-relay'],
	['PATCH', /^\/api\/settings\/push-relay$/, '../settings/push-relay'],
	['GET', /^\/api\/settings\/network$/, '../settings/network'],
	['PATCH', /^\/api\/settings\/network$/, '../settings/network-saved'],
	['GET', /^\/api\/settings\/appearance$/, '../settings/appearance'],
	['GET', /^\/api\/pbx\/status$/, '../settings/pbx-status-up']
];

/** Writes the server answers with step_up_required without a recent step-up */
const NEEDS_STEP_UP: [string, RegExp][] = [
	['DELETE', /^\/api\/users\/\d+\/second-factor$/],
	['POST', /^\/api\/users\/\d+\/password-link$/],
	['POST', /^\/api\/tokens$/],
	['PATCH', /^\/api\/settings\/accounts$/]
];

function send(
	res: http.ServerResponse,
	status: number,
	body: unknown,
	headers: Record<string, string> = {}
): void {
	res.writeHead(status, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store', ...headers });
	res.end(JSON.stringify(body));
}

async function bodyOf(req: http.IncomingMessage): Promise<Record<string, unknown>> {
	let text = '';
	for await (const chunk of req) text += String(chunk);
	try {
		return text ? (JSON.parse(text) as Record<string, unknown>) : {};
	} catch {
		return {};
	}
}

/** Answers the request when it is one of the people pages'; false when not */
export async function accountsAnswer(
	req: http.IncomingMessage,
	res: http.ServerResponse,
	url: URL
): Promise<boolean> {
	const method = req.method ?? 'GET';
	const p = url.pathname;
	const stepped = /(?:^|;\s*)fixture_step_up=1/.test(req.headers.cookie ?? '');

	if (method === 'POST' && p === '/api/auth/step-up') {
		const body = await bodyOf(req);
		if (body.password !== STEP_UP_PASSWORD) {
			send(res, 403, { success: false, error: 'The password or code is wrong.', code: 'step_up_failed' });
			return true;
		}
		send(res, 200, read('step-up'), { 'Set-Cookie': 'fixture_step_up=1; Path=/; SameSite=Lax' });
		return true;
	}
	if (NEEDS_STEP_UP.some(([m, re]) => m === method && re.test(p)) && !stepped) {
		send(res, 403, {
			success: false,
			error: 'Confirm your password first.',
			code: 'step_up_required'
		});
		return true;
	}
	if (method === 'DELETE' && /^\/api\/users\/\d+\/second-factor$/.test(p)) {
		send(res, 200, read('user'));
		return true;
	}
	if (method === 'GET' && p === '/api/sessions') {
		send(res, 200, {
			success: true,
			data: {
				items: [
					{
						id: '1',
						account_id: '1',
						username: 'erika',
						display_name: 'Erika Mustermann',
						ip: '127.0.0.1',
						user_agent: 'Mozilla/5.0 Chrome/120.0 Linux',
						created_at: '2026-12-08T08:00:00.000Z',
						last_seen_at: '2026-12-08T09:00:00.000Z',
						expires_at: '2026-12-09T09:00:00.000Z',
						remember: false,
						impersonating_id: null,
						current: true,
						can_end: false
					}
				],
				total: 1,
				limit: 50,
				offset: 0
			}
		});
		return true;
	}
	const emptyPage = { success: true, data: { items: [], total: 0, limit: 50, offset: 0 } };
	if (
		method === 'GET' &&
		(p === '/api/webhooks' ||
			p === '/api/route-points' ||
			p === '/api/event-types' ||
			p === '/api/discord/bots')
	) {
		send(res, 200, emptyPage);
		return true;
	}
	if (
		method === 'GET' &&
		(p === '/api/themes' ||
			p === '/api/packages/directories' ||
			p === '/api/packages/keys' ||
			p === '/api/packages/signers')
	) {
		send(res, 200, { success: true, data: { items: [], total: 0 } });
		return true;
	}
	if (method === 'GET' && p === '/api/packages/policy') {
		send(res, 200, { success: true, data: { require_signed_packages: false } });
		return true;
	}
	const deptThemeMatch = /^\/api\/departments\/(\d+)\/theme$/.exec(p);
	if (method === 'GET' && deptThemeMatch) {
		send(res, 200, {
			success: true,
			data: {
				department_id: deptThemeMatch[1],
				theme_package_id: null,
				theme_mode: 'auto',
				accent_light: '',
				accent_dark: ''
			}
		});
		return true;
	}
	if (method === 'GET' && p === '/api/clicktocall/me') {
		send(res, 200, {
			success: true,
			data: {
				account: { username: 'e2e_owner', name: 'Clara Fernhill' },
				extension: null,
				devices: [],
				calling: false
			}
		});
		return true;
	}
	if (method === 'GET' && p === '/api/call-flows/settings') {
		send(res, 200, {
			success: true,
			data: {
				allowed_networks: [],
				allow_http: false,
				sms_per_flow_hour: 20,
				sms_per_recipient_day: 3,
				mails_per_flow_hour: 60,
				mails_per_recipient_day: 100,
				posts_per_flow_hour: 120
			}
		});
		return true;
	}
	if (method === 'GET' && p === '/api/settings/monitor') {
		send(res, 200, { success: true, data: { tone: true } });
		return true;
	}
	if (method === 'GET' && p === '/api/calling/call-handling') {
		send(res, 200, {
			success: true,
			data: {
				music_on_hold_class: 'default',
				transfer_ring_seconds: 20,
				transfer_ring_back: true,
				dial_by_name_per_day: 30
			}
		});
		return true;
	}
	if (method === 'GET' && p === '/api/music/classes') {
		send(res, 200, { success: true, data: { items: [], total: 0, limit: 1000, offset: 0 } });
		return true;
	}
	if (method === 'GET' && p === '/api/settings/logs') {
		send(res, 200, {
			success: true,
			data: {
				event_retention_days: 90,
				agent_state_retention_days: 90,
				report_run_retention_days: 90,
				min_days: 1,
				max_days: 3650
			}
		});
		return true;
	}
	if (method === 'GET' && p === '/api/settings/call-records') {
		send(res, 200, {
			success: true,
			data: {
				enabled: false,
				mode: 'file',
				format: 'csv',
				fields: ['id', 'started_at', 'to_number', 'talk_ms'],
				department_id: '',
				file_name: 'calls',
				max_file_mb: 10,
				max_total_mb: 1000,
				keep_days: 0,
				host: '',
				port: 0,
				tls: true,
				ca_certificate: '',
				allow_plain: false,
				available_fields: ['id', 'started_at', 'to_number', 'talk_ms', 'outcome'],
				folder: '/var/lib/neopbx/call-records',
				status: { waiting: 0, dropped: 0, last_written_at: null, last_error: '', failing_since: null }
			}
		});
		return true;
	}
	if (method === 'GET' && p === '/api/security/weak-passwords') {
		send(res, 200, { success: true, data: { items: [], total: 0, limit: 500, offset: 0 } });
		return true;
	}
	if (method === 'GET' && p === '/api/security/countries') {
		send(res, 200, { success: true, data: [{ code: '49', regions: ['DE'] }] });
		return true;
	}
	const route = ROUTES.find(([m, re]) => m === method && re.test(p));
	if (!route) return false;
	const [, , answer, status = 200] = route;
	if (method !== 'GET') await bodyOf(req);
	send(res, status, answer ? read(answer) : { success: true });
	return true;
}
