<!--
  One person (/admin/people/users/<id>, account.view): what were four pages
  before (the account, the extension, its devices, the voicemail box) on
  one page (docs/people.md).

  - At the top whether a call reaches them now and what happens to it
    (GET /api/people/{id}), kept current by the console events.
  - One form with one Save: name and address (account.edit, PATCH
    /api/users/{id}), the extension's number, department and outbound caller
    ID (extension.edit, PATCH /api/extensions/{id}), where calls go when
    nobody answers, the line is busy or no device is online (the rules of
    the status Available; forwarding.edit or extension.edit, PATCH
    .../forwarding), and the voicemail box on or off with its mail
    (voicemail.edit, PATCH /api/voicemail/boxes/{id}). Each part is sent only
    when it changed, through the route the old page used, so the server
    checks it as before. A person without an extension gets Add extension.
  - Devices (DevicesSection): state, add, passwords, on and off, delete.
  - Sign-in and access (AccessSection): departments and roles, system role,
    panel access, sessions.
  - Passkeys (PasskeysSection): remove one.
  - The menu's Change sign-in method (SignInSourceSheet).
  - App invitations (InvitationsSection): Invite to the app for an account
    that never signed in, the invitations with where each stands, withdraw.
  - The menu: change or remove the profile picture (account.edit), a password link, Invite to the app, removing the second factor, Sign in as, the
    audit log, all rules and statuses, the extension's other settings.
  - Disable, enable and delete the account, switch off and delete the
    extension, apart at the end.

  A part the caller may not see is not shown: the server leaves it out of
  the answer, and the page says nothing about it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { mailAddressSetting } from '#lib/people/mail-address.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { deleteExtension, getExtension, updateExtension, type Extension } from '#lib/api/extensions.ts';
	import { allDIDs, type DID } from '#lib/api/trunks.ts';
	import {
		getForwarding,
		listForwardTargets,
		listStatuses,
		updateForwarding,
		type Forwarding
	} from '#lib/api/forwarding.ts';
	import type { DestinationOption } from '#lib/api/trunks.ts';
	import { getPerson, type Engine, type Person, type PersonDetail } from '#lib/api/people.ts';
	import {
		createPasswordLink,
		deleteUser,
		disableUser,
		enableUser,
		releaseDirectoryEntry,
		removeSecondFactor,
		removeUserAvatar,
		setUserAvatar,
		updateUser,
		type PasswordLink
	} from '#lib/api/users.ts';
	import { getBox, listBoxes, updateBox, type Box } from '#lib/api/voicemail.ts';
	import { removePersonFax, setPersonFax, type DIDFax, type PersonFax } from '#lib/api/fax.ts';
	import { allItems } from '#lib/api/pages.ts';
	import ExtensionSheet from '#lib/extensions/ExtensionSheet.svelte';
	import FaxSwitch from '#lib/fax/FaxSwitch.svelte';
	import { directNumbers, personTakesFaxes } from '#lib/fax/listen.ts';
	import { profileForm, profileOf, firstIncomplete, type ProfileForm } from '#lib/forwarding/forwarding.ts';
	import TargetPicker, { type BoxChoice, type ExtensionChoice } from '#lib/forwarding/TargetPicker.svelte';
	import { formatWords, timeZones } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { link } from '#lib/nav.ts';
	import PasswordLinkView from '#lib/people/PasswordLinkView.svelte';
	import PersonMark from '#lib/people/PersonMark.svelte';
	import { applyEvent, deviceWords, markOf, personState } from '#lib/people/reach.ts';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { avatarDirectory, setDirectoryVersion } from '#lib/state/avatars.svelte.ts';
	import { can, canWrite, holdsIn, session } from '#lib/state/session.svelte.ts';
	import AttentionRow from '#lib/ui/AttentionRow.svelte';
	import Button from '#lib/ui/Button.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { FormStatus } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { clashes, keepEdits } from '#lib/util/edits.ts';
	import { ICONS } from '#lib/util/display.ts';
	import AccessSection from './AccessSection.svelte';
	import DevicesSection from './DevicesSection.svelte';
	import InvitationsSection from './InvitationsSection.svelte';
	import PasskeysSection from './PasskeysSection.svelte';
	import SignInSourceSheet from './SignInSourceSheet.svelte';
	import SignInAsDialog from './SignInAsDialog.svelte';

	const allowed = can('account.view');
	const id = $derived(page.params.id ?? '');
	const self = $derived(id === (session.user?.id ?? ''));

	/* ── Data: the person once, the parts the caller may see once, then the events ── */

	let person = $state.raw<Person | null>(null);
	let engine = $state<Engine>('off');
	/** What the server lets the caller change of this person, for its departments */
	let may = $state.raw<PersonDetail['may']>({
		edit_account: false,
		manage_sign_in: false,
		delete_account: false,
		release_directory_entry: false,
		edit_extension: false,
		delete_extension: false,
		edit_status: false,
		edit_forwarding: false,
		edit_voicemail: false
	});
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let forwarding = $state.raw<Forwarding | null>(null);
	let box = $state.raw<Box | null>(null);
	/** The extension's updated_at as loaded: its change is refused when someone saved it since */
	let extensionVersion = $state('');
	/** Why a part of the person could not be read, '' when it was */
	let forwardingError = $state('');
	let boxError = $state('');
	let extensionError = $state('');

	/** The first load of the person shown, with its parts */
	let loaded = Promise.resolve();

	/**
	 * Loads the person and the form. `keep` (a live resync, an action that
	 * takes effect at once) keeps what the admin edited and has not saved yet.
	 */
	async function load(keep = false) {
		let extensionWas = person?.extension?.id;
		const boxWas = box?.id;
		let versions = versionsNow();
		try {
			const { engine: state, may: mayHere, ...p } = await getPerson(id);
			const first = !person;
			person = p;
			engine = state;
			may = mayHere;
			loadError = null;
			notFound = false;
			if (first) {
				// The form shows from here on: what is typed while the parts load stays
				reset();
				extensionWas = p.extension?.id;
				versions = versionsNow();
			}
			await Promise.all([loadForwarding(p, keep), loadBox(p, keep), loadExtensionVersion(p, keep)]);
			const edits =
				(keep || first) && dirty
					? { mine: $state.snapshot(values) as Values, was: JSON.parse(initial) as Values }
					: null;
			reset();
			if (edits) {
				const fresh = values;
				values = withoutGone(keepEdits(fresh, edits.mine, edits.was), fresh, extensionWas, boxWas);
				const both = clashes(fresh, edits.mine, edits.was).filter((k) => values[k] !== fresh[k]);
				holdBack(both, edits.was, versions);
			}
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('users.load_failed');
		}
	}

	type Part = 'account' | 'extension' | 'forwarding' | 'box';
	const versionsNow = (): Record<Part, string> => ({
		account: person?.user.updated_at ?? '',
		extension: extensionVersion,
		forwarding: forwarding?.updated_at ?? '',
		box: box?.updated_at ?? ''
	});

	/**
	 * A field somebody else changed too stays on the copy it was typed on: the
	 * next Save of its part is refused, and the page then names the change
	 * instead of saving over it unseen.
	 */
	function holdBack(fields: (keyof Values)[], was: Values, versions: Record<Part, string>) {
		if (!fields.length) return;
		const base = JSON.parse(initial) as Values;
		for (const f of fields) {
			(base as unknown as Record<string, unknown>)[f] = was[f];
			const part = PART[f];
			const updated_at = versions[part];
			if (part === 'account' && person) person = { ...person, user: { ...person.user, updated_at } };
			else if (part === 'extension') extensionVersion = updated_at;
			else if (part === 'forwarding' && forwarding) forwarding = { ...forwarding, updated_at };
			else if (part === 'box' && box) box = { ...box, updated_at };
		}
		initial = JSON.stringify(base);
	}

	/** Drops edits of an extension or a mailbox that is gone or another one now: their fields are hidden or not about it */
	function withoutGone(kept: Values, fresh: Values, extensionWas?: string, boxWas?: string): Values {
		const { number, department_id, caller_id, profile, box_enabled, box_mail } = fresh;
		const out = { ...kept };
		if (!extensionWas || person?.extension?.id !== extensionWas)
			Object.assign(out, { number, department_id, caller_id, profile });
		// The rules could not be read
		if (!profile) out.profile = null;
		if (!boxWas || box?.id !== boxWas) Object.assign(out, { box_enabled, box_mail });
		return out;
	}

	// With `keep`, a part that cannot be read again stays as it was loaded: its
	// version still refuses a Save over somebody else's change.

	/** The sentence for a part that failed to load, '' for one the caller may not see */
	const partError = (err: unknown) =>
		err instanceof ApiError && (err.isPermission || err.status === 404)
			? ''
			: err instanceof Error && err.message
				? err.message
				: t('forwarding.load_failed');

	async function loadForwarding(p: Person, keep: boolean) {
		const seen = can('status.edit') || can('forwarding.edit') || can('extension.view') || self;
		if (!keep || !p.extension || !seen) forwarding = null;
		forwardingError = '';
		if (!p.extension || !seen) return;
		try {
			forwarding = await getForwarding(p.extension.id);
		} catch (err) {
			const text = partError(err);
			if (!text) forwarding = null;
			else if (!forwarding) forwardingError = text;
		}
	}

	async function loadExtensionVersion(p: Person, keep: boolean) {
		if (!keep || !p.extension) extensionVersion = '';
		extensionError = '';
		if (!p.extension || !canEditExtension) return;
		try {
			extensionVersion = (await getExtension(p.extension.id)).updated_at;
		} catch {
			if (!extensionVersion) extensionError = t('extensions.load_failed');
		}
	}

	async function loadBox(p: Person, keep: boolean) {
		if (!keep || box?.id !== p.voicemail_box_id) box = null;
		boxError = '';
		if (!p.voicemail_box_id) return;
		try {
			box = await getBox(p.voicemail_box_id);
		} catch (err) {
			const text = partError(err);
			if (!text) box = null;
			else if (!box) boxError = text;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			person = null;
			loaded = load();
			void roleList.load();
		});
	});

	$effect(() => setPageTitle(person?.user.display_name ?? null));

	$effect(() => {
		if (!allowed) return;
		return onConsoleEvents((event) => {
			if (!person) return;
			if (event.type === 'resync') return void load(true);
			if (event.type === 'pbx.link') {
				engine = (event.link as { connected?: boolean } | undefined)?.connected
					? 'connected'
					: 'disconnected';
				return void load(true);
			}
			const next = applyEvent(person, event, engine);
			if (next) person = next;
		});
	});

	let departments = $state.raw<Department[]>([]);
	let dids = $state.raw<DID[]>([]);
	async function loadDIDs(signal?: AbortSignal) {
		if (!can('number.view')) return;
		try {
			dids = await allDIDs(signal);
		} catch {
			// The numbers stay as they were read before
		}
	}

	// The person's own numbers (#1300): one switch lets all of them take
	// faxes into the person's own box (PUT/DELETE /api/users/{id}/fax)
	const ownNumbers = $derived(directNumbers(dids, person?.extension?.id));
	const personFax = $derived<DIDFax | null>(
		personTakesFaxes(ownNumbers) ? (ownNumbers[0]?.fax_detection ?? null) : null
	);

	/** Takes the numbers' new state from the answer, so the switch and the list agree */
	function keepFax(r: PersonFax): DIDFax | null {
		const by = new Map(r.numbers.map((n) => [n.did_id, n.fax_detection]));
		dids = dids.map((d) => (by.has(d.id) ? { ...d, fax_detection: by.get(d.id) ?? null } : d));
		return personTakesFaxes(directNumbers(dids, person?.extension?.id))
			? { box_id: r.box_id, box_name: r.box_name }
			: null;
	}
	let extensions = $state.raw<ExtensionChoice[]>([]);
	let boxes = $state.raw<BoxChoice[]>([]);
	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		untrack(() => {
			if (can('department.view'))
				allDepartments(ctrl.signal).then(
					(list) => (departments = list),
					() => (departments = [])
				);
			void loadDIDs(ctrl.signal);
			// The targets a rule may name, as the status page offers them
			allItems((limit, offset) => listStatuses({ limit, offset })).then(
				(list) => (extensions = list.map((x) => ({ id: x.extension_id, number: x.number, name: x.name }))),
				() => (extensions = [])
			);
			if (can('voicemail.view'))
				allItems((limit, offset) => listBoxes({ limit, offset })).then(
					(list) => (boxes = list.map((b) => ({ id: b.id, number: b.number, name: b.name }))),
					() => (boxes = [])
				);
		});
		return () => ctrl.abort();
	});

	/* ── What the person may do here: the server says it for this person's departments (may) ── */

	const canEditAccount = $derived(canWrite('account.edit') && !self && may.edit_account);
	// How the person signs in: for somebody who can open a door that takes the right to set doors up
	const canManageSignIn = $derived(canEditAccount && may.manage_sign_in);
	const canEditExtension = $derived(canWrite('extension.edit') && may.edit_extension);
	const canDeleteExtension = $derived(canWrite('extension.delete') && may.delete_extension);
	const canDeleteAccount = $derived(canWrite('account.delete') && !self && may.delete_account);
	const canImpersonate = $derived(
		canWrite('account.impersonate') && !self && person?.user.status === 'active'
	);
	const canEditForwarding = $derived(
		may.edit_forwarding && (self || canWrite('forwarding.edit') || canWrite('extension.edit'))
	);
	// The queues, ring groups, menus and other places a rule may name
	let places = $state.raw<DestinationOption[]>([]);
	const targetsOf = $derived(canEditForwarding ? (person?.extension?.id ?? '') : '');
	$effect(() => {
		const id = targetsOf;
		if (!id) return;
		const ctrl = new AbortController();
		listForwardTargets(id, ctrl.signal).then(
			(list) => (places = list),
			() => {}
		);
		return () => ctrl.abort();
	});
	const canEditBox = $derived(canWrite('voicemail.edit') && may.edit_voicemail);
	const canAudit = can('audit.view');

	/* ── The one form ── */

	interface Values {
		first_name: string;
		last_name: string;
		email: string;
		language: string;
		time_zone: string;
		number: string;
		department_id: string;
		caller_id: string;
		profile: ProfileForm | null;
		box_enabled: boolean;
		box_mail: boolean;
	}

	let values = $state<Values>(empty());
	let initial = $state.raw<string>('');
	let status = $state<FormStatus>({ state: 'idle', message: '' });
	let busy = $state(false);

	function empty(): Values {
		return {
			first_name: '',
			last_name: '',
			email: '',
			language: '',
			time_zone: '',
			number: '',
			department_id: '',
			caller_id: '',
			profile: null,
			box_enabled: false,
			box_mail: false
		};
	}

	function current(): Values {
		const p = person;
		if (!p) return empty();
		const available = forwarding?.profiles.find((f) => f.status === 'available');
		return {
			first_name: p.user.first_name,
			last_name: p.user.last_name,
			email: p.user.email,
			language: p.user.language,
			time_zone: p.user.time_zone,
			number: p.extension?.number ?? '',
			department_id: p.extension?.department_id ?? '',
			caller_id: p.extension?.outbound_caller_id ?? '',
			profile: available ? profileForm(available) : null,
			box_enabled: box?.enabled ?? false,
			box_mail: box ? box.delivery !== 'none' : false
		};
	}

	function reset() {
		values = current();
		initial = JSON.stringify(values);
	}

	const dirty = $derived(!!person && JSON.stringify(values) !== initial);

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!person || busy) return;
		// A Save right after the page came waits for the versions its parts go out with
		busy = true;
		await loaded;
		busy = false;
		const before = JSON.parse(initial) as Values;
		const v = $state.snapshot(values) as Values;
		if (v.email && !v.email.includes('@')) {
			status = { state: 'error', message: t('users.email_invalid') };
			return;
		}
		if (v.profile && firstIncomplete(v.profile)) {
			status = { state: 'error', message: t('people.forwarding_incomplete') };
			return;
		}
		busy = true;
		status = { state: 'saving', message: '' };
		const problems: string[] = [];
		let changedMeanwhile = false;
		const p = person;
		// The values the server holds now: a part that saved moves here, so
		// after a refused part a second Save sends only what is still unsaved
		const saved: Values = { ...before };
		const step = async (fields: (keyof Values)[], fn: () => Promise<unknown>) => {
			try {
				await fn();
				for (const f of fields) (saved as unknown as Record<string, unknown>)[f] = v[f];
			} catch (err) {
				if (err instanceof ApiError && err.code === 'changed_meanwhile') changedMeanwhile = true;
				else problems.push(failureText(err, t('users.action_failed')) ?? t('users.action_failed'));
			}
		};
		// Only the fields that changed go out, each part with the version it was loaded at
		const account = changedOf(v, before, {
			first_name: v.first_name.trim(),
			last_name: v.last_name.trim(),
			email: v.email.trim(),
			language: v.language,
			time_zone: v.time_zone
		});
		if (Object.keys(account).length)
			await step(['first_name', 'last_name', 'email', 'language', 'time_zone'], () =>
				withStepUp(() => updateUser(p.user.id, account, p.user.updated_at)).then((u) => {
					// The next Save of this part goes on the copy this one made
					if (person) person = { ...person, user: u };
				})
			);
		const ext = p.extension;
		const extensionChange = changedOf(v, before, {
			number: v.number.trim(),
			department_id: v.department_id,
			caller_id: v.caller_id
		});
		if (ext && Object.keys(extensionChange).length) {
			const { caller_id, ...rest } = extensionChange;
			await step(['number', 'department_id', 'caller_id'], async () => {
				// Without its version another admin's change would go unnoticed
				if (!extensionVersion) throw new Error(t('extensions.load_failed'));
				// A move that keeps recordings for less needs a step-up (#2891)
				const x = await withStepUp(() =>
					updateExtension(
						ext.id,
						{ ...rest, ...(caller_id !== undefined ? { outbound_caller_id: caller_id } : {}) },
						extensionVersion
					)
				);
				extensionVersion = x.updated_at;
			});
		}
		if (ext && forwarding && v.profile && JSON.stringify(v.profile) !== JSON.stringify(before.profile)) {
			// Only the profile this page edits: the other statuses' rules stay as they are
			const profiles = [profileOf(v.profile)];
			const f = forwarding;
			// On the version it was loaded at: a change someone made since,
			// another admin or the person in the web caller, is not overwritten
			await step(['profile'], () =>
				updateForwarding(ext.id, { profiles }, f.updated_at).then((next) => {
					forwarding = next;
				})
			);
		}
		if (box && (v.box_enabled !== before.box_enabled || v.box_mail !== before.box_mail)) {
			const b = box;
			await step(['box_enabled', 'box_mail'], () =>
				updateBox(
					b.id,
					{
						...(v.box_enabled !== before.box_enabled ? { enabled: v.box_enabled } : {}),
						...(v.box_mail !== before.box_mail ? { delivery: v.box_mail ? 'attach' : 'none' } : {})
					},
					b.updated_at
				).then((next) => {
					box = next;
				})
			);
		}
		busy = false;
		if (changedMeanwhile) {
			// Measured against what is saved now, so the parts this Save made
			// are not named as the other admin's
			await showChangedMeanwhile(v, saved, problems);
			return;
		}
		if (problems.length) {
			initial = JSON.stringify(saved);
			status = { state: 'error', message: problems.join(' ') };
			return;
		}
		await load();
		status = { state: 'saved', message: t('users.saved_done', { name: person?.user.display_name ?? '' }) };
	}

	/** The fields of `next` whose form value differs from the loaded one */
	function changedOf<K extends keyof Values, T extends Partial<Record<K, unknown>>>(
		mine: Values,
		was: Values,
		next: T
	): Partial<T> {
		const out: Partial<T> = {};
		for (const key of Object.keys(next) as (keyof T & K)[]) {
			if (JSON.stringify(mine[key]) !== JSON.stringify(was[key])) out[key] = next[key];
		}
		return out;
	}

	/** Which part a field is saved with */
	const PART: Record<keyof Values, Part> = {
		first_name: 'account',
		last_name: 'account',
		email: 'account',
		language: 'account',
		time_zone: 'account',
		number: 'extension',
		department_id: 'extension',
		caller_id: 'extension',
		profile: 'forwarding',
		box_enabled: 'box',
		box_mail: 'box'
	};

	const FIELD_LABEL: Record<keyof Values, string> = {
		first_name: 'users.first_name',
		last_name: 'users.last_name',
		email: 'users.email',
		language: 'users.language',
		time_zone: 'users.time_zone',
		number: 'people.extension',
		department_id: 'users.department',
		caller_id: 'extensions.caller_id',
		profile: 'people.section_forwarding',
		box_enabled: 'people.voicemail_box',
		box_mail: 'people.voicemail_mail'
	};

	/**
	 * Someone saved this person after the page loaded it: load the person
	 * again, name what they changed, and keep this admin's own edits of the
	 * other fields, so a second Save sends those on the current copy.
	 */
	async function showChangedMeanwhile(mine: Values, was: Values, problems: string[]) {
		const extensionWas = person?.extension?.id;
		const boxWas = box?.id;
		await load();
		const fresh = JSON.parse(initial) as Values;
		const keys = Object.keys(FIELD_LABEL) as (keyof Values)[];
		const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
		const theirs = keys.filter((k) => !same(fresh[k], was[k]));
		const merged = { ...fresh } as Record<string, unknown>;
		for (const k of keys) if (!same(mine[k], was[k]) && !theirs.includes(k)) merged[k] = mine[k];
		values = withoutGone(merged as unknown as Values, fresh, extensionWas, boxWas);
		const said = theirs.length
			? t('people.changed_meanwhile', { fields: formatWords(theirs.map((k) => t(FIELD_LABEL[k]))) })
			: t('people.changed_meanwhile_other');
		status = { state: 'error', message: [said, ...problems].join(' ') };
	}

	/* ── Actions that take effect at once ── */

	let passwordLink = $state.raw<PasswordLink | null>(null);
	let addressSetting = $state('');
	/** Bumped by the menu's Invite to the app; the invitations section opens its dialog */
	let inviteRequest = $state(0);
	let signInAs = $state(false);
	/** The sheet that says where the person signs in */
	let sourceOpen = $state(false);
	/** The sheet that adds an extension, or the settings of the one the person has */
	let extensionSheet = $state.raw<{ extension: Extension | null } | null>(null);
	let actionBusy = $state('');

	const failed = (err: unknown) => {
		const text = failureText(err, t('users.action_failed'));
		if (text) toast.error(text);
	};

	async function makeLink() {
		if (!person) return;
		addressSetting = '';
		actionBusy = 'link';
		try {
			const u = person.user;
			// The link goes by mail only when the server can send mail; else it is shown to copy
			passwordLink = await withStepUp(() => createPasswordLink(u.id, !!u.email && session.mailReady));
		} catch (err) {
			addressSetting = mailAddressSetting(err);
			if (!addressSetting) failed(err);
		} finally {
			actionBusy = '';
		}
	}

	/** The admin vouches that the address is the person's, so single sign-on may link it */
	async function confirmAddress() {
		if (!person) return;
		const u = person.user;
		const ok = await confirm({
			title: t('users.email_mark_confirmed_title', { email: u.email }),
			message: t('users.email_mark_confirmed_body', { name: u.display_name }),
			confirmLabel: t('users.email_mark_confirmed')
		});
		if (!ok) return;
		actionBusy = 'email';
		try {
			const saved = await withStepUp(() => updateUser(u.id, { email_confirmed: true }));
			if (person) person = { ...person, user: saved };
			toast.success(t('users.email_marked_confirmed'));
		} catch (err) {
			failed(err);
		} finally {
			actionBusy = '';
		}
	}

	/** The hidden file control of Change picture */
	let pictureInput = $state<HTMLInputElement | null>(null);
	const hasPicture = $derived(!!person && avatarDirectory.versions.has(person.user.id));

	async function changePicture(remove: boolean) {
		if (!person) return;
		const u = person.user;
		const file = pictureInput?.files?.[0];
		if (pictureInput) pictureInput.value = '';
		if (!remove && !file) return;
		try {
			const s = remove ? await removeUserAvatar(u.id) : await setUserAvatar(u.id, file as File);
			setDirectoryVersion(u.id, s.avatar_version, u.username);
			toast.success(remove ? t('account.picture_removed') : t('account.picture_saved'));
		} catch (err) {
			failed(err);
		}
	}

	async function dropFactor() {
		if (!person) return;
		const u = person.user;
		const ok = await confirm({
			title: t('users.remove_factor_title'),
			message: t('users.remove_factor_confirm', { name: u.display_name }),
			confirmLabel: t('users.remove_factor'),
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeSecondFactor(u.id));
			toast.success(t('users.factor_removed', { name: u.display_name }));
			void load(true);
		} catch (err) {
			failed(err);
		}
	}

	/** A disabled directory account lets its entry go to whoever has it in the directory now */
	async function releaseEntry() {
		if (!person) return;
		const u = person.user;
		const ok = await confirm({
			title: t('users.release_entry_title'),
			message: t('users.release_entry_confirm', { name: u.display_name }),
			confirmLabel: t('users.release_entry'),
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => releaseDirectoryEntry(u.id));
			toast.success(t('users.entry_released', { name: u.display_name }));
			void load(true);
		} catch (err) {
			failed(err);
		}
	}

	async function setDisabled(disable: boolean) {
		if (!person) return;
		const u = person.user;
		if (disable) {
			const ok = await confirm({
				title: t('users.disable_title'),
				message: t('users.disable_confirm', { name: u.display_name }),
				confirmLabel: t('users.disable'),
				confirmIcon: ICONS.disable,
				danger: true
			});
			if (!ok) return;
		}
		actionBusy = 'status';
		try {
			await withStepUp(() => (disable ? disableUser(u.id) : enableUser(u.id)));
			toast.success(t(disable ? 'users.disabled_done' : 'users.enabled_done', { name: u.display_name }));
			void load(true);
		} catch (err) {
			failed(err);
		} finally {
			actionBusy = '';
		}
	}

	async function removeAccount() {
		if (!person) return;
		const u = person.user;
		const ok = await confirm({
			title: t('users.delete_title'),
			message: t('users.delete_confirm', { name: u.display_name }),
			confirmLabel: t('users.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		actionBusy = 'delete';
		try {
			await withStepUp(() => deleteUser(u.id));
			toast.success(t('users.deleted_done', { name: u.display_name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/people'));
		} catch (err) {
			failed(err);
		} finally {
			actionBusy = '';
		}
	}

	async function openExtension() {
		const x = person?.extension;
		if (!x) return;
		try {
			extensionSheet = { extension: await getExtension(x.id) };
		} catch (err) {
			failed(err);
		}
	}

	async function setExtensionEnabled(enabled: boolean) {
		const x = person?.extension;
		if (!x) return;
		if (!enabled) {
			const ok = await confirm({
				title: t('extensions.disable_title'),
				message: t('extensions.disable_confirm', { number: x.number, name: x.name }),
				confirmLabel: t('extensions.disable'),
				confirmIcon: ICONS.disable,
				danger: true
			});
			if (!ok) return;
		}
		actionBusy = 'extension';
		try {
			await updateExtension(x.id, { enabled });
			toast.success(
				t(enabled ? 'extensions.enabled_done' : 'extensions.disabled_done', { number: x.number })
			);
			void load(true);
		} catch (err) {
			failed(err);
		} finally {
			actionBusy = '';
		}
	}

	async function removeExtension() {
		const x = person?.extension;
		if (!x) return;
		const ok = await confirm({
			title: t('extensions.delete_title'),
			message: t('extensions.delete_confirm', { number: x.number, name: x.name }),
			confirmLabel: t('extensions.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		actionBusy = 'delete-extension';
		try {
			await deleteExtension(x.id);
			toast.success(t('extensions.deleted_done', { number: x.number }));
			void load(true);
		} catch (err) {
			failed(err);
		} finally {
			actionBusy = '';
		}
	}

	/* ── Parts ── */

	const personNow = $derived(person ? personState(person) : null);
	const band = $derived.by(() => {
		const p = person;
		if (!p) return null;
		const onDevices = (p.devices ?? []).filter((d) => d.enabled && d.state === 'online');
		const words = deviceWords(onDevices).map((k) => t(k));
		const list = joinParts(words);
		switch (p.reach) {
			case 'reachable':
				return personNow?.key === 'people.state_on_call'
					? {
							tone: 'good',
							title: t('people.band_on_call'),
							text: t('people.band_on_call_text', { devices: list })
						}
					: {
							tone: 'good',
							// Another status than Available is what a caller meets first
							title: personNow?.key.startsWith('forwarding.') ? t(personNow.key) : t('people.band_reachable'),
							text: t('people.band_reachable_text', { devices: list })
						};
			case 'unreachable':
				return { tone: 'warn', title: t('people.band_unreachable'), text: t('people.band_unreachable_text') };
			case 'no_device':
				return { tone: 'warn', title: t('people.band_no_device'), text: t('people.band_no_device_text') };
			case 'extension_off':
				return {
					tone: 'warn',
					title: t('people.band_extension_off'),
					text: t('people.band_extension_off_text')
				};
			case 'no_extension':
				return {
					tone: 'neutral',
					title: t('people.band_no_extension'),
					text: t('people.band_no_extension_text')
				};
			case 'disabled':
				return { tone: 'neutral', title: t('people.band_disabled'), text: t('people.band_disabled_text') };
			default:
				return { tone: 'neutral', title: t('people.band_unknown'), text: t('people.band_unknown_text') };
		}
	});

	// An extension moves only to a department where the caller may edit extensions
	const departmentOptions = $derived(
		departments
			.filter((d) => d.id === person?.extension?.department_id || holdsIn('extension.edit', d.id))
			.map((d) => ({ value: d.id, label: d.name }))
	);
	const languageOptions = $derived([
		{ value: '', label: t('users.language_default') },
		...(session.raw?.lang.available ?? []).map((l) => ({ value: l.code, label: l.native }))
	]);
	const zoneOptions = $derived(timeZones({ none: t('users.zone_default'), current: person?.user.time_zone }));
	const callerOptions = $derived.by(() => {
		const own = dids.filter((d) => d.department_id === values.department_id);
		return [
			{ value: '', label: t('extensions.caller_id_main') },
			...own.map((d) => ({ value: d.number, label: phoneText(d.number) })),
			...(values.caller_id && !own.some((d) => d.number === values.caller_id)
				? [{ value: values.caller_id, label: phoneText(values.caller_id) }]
				: [])
		];
	});
	const roleLine = $derived(
		person ? person.user.system_role_label || person.user.memberships[0]?.role_label || '' : ''
	);
	const directLine = $derived(joinParts((person?.direct_numbers ?? []).map((n) => phoneText(n))));
</script>

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page page-reading">
		<div class="page-head"><h1>{t('users.not_found_title')}</h1></div>
		<p>{t('users.not_found')}</p>
		<p><Button href={link('/admin/people')} icon={ICONS.open}>{t('users.back_to_list')}</Button></p>
	</div>
{:else if loadError}
	<div class="page page-reading">
		<States kind="error" message={loadError} onretry={() => void load(true)} />
	</div>
{:else if !person}
	<div class="page page-reading"><States kind="loading" message={t('users.loading_one')} /></div>
{:else}
	{@const p = person}
	<div class="page page-reading person-page">
		<a class="back" href={link('/admin/people')}>
			<span aria-hidden="true">←</span>
			{t('server.nav.entry_people')}
		</a>
		<div class="head">
			<PersonMark name={p.user.display_name} size="lg" mark={markOf(p)} id={p.user.id} />
			<div class="head-copy">
				<h1>{p.user.display_name}</h1>
				<p class="meta">
					{#if p.extension}<span>{t('people.extension_number', { number: p.extension.number })}</span>{/if}
					{#if p.extension?.department_name || p.user.memberships[0]}<span
							>{p.extension?.department_name || p.user.memberships[0]?.department_name}</span
						>{/if}
					{#if roleLine}<span>{roleLine}</span>{/if}
					{#if directLine}<span>{directLine}</span>{/if}
					{#if self}<span>{t('users.this_is_you')}</span>{/if}
				</p>
			</div>
			<MenuButton class="more-actions" label={t('users.more')}>
				{#if canManageSignIn && p.user.identity_source === 'local'}
					<MenuItem class="act-link" icon={ICONS.link} haspopup="dialog" onselect={() => void makeLink()}
						>{t('users.password_link_menu')}</MenuItem
					>
				{/if}
				{#if canManageSignIn && p.user.identity_source === 'local' && !p.user.last_sign_in_at && !p.user.has_password}
					<MenuItem class="act-invite" icon={ICONS.add} haspopup="dialog" onselect={() => inviteRequest++}
						>{t('people.invite_menu')}</MenuItem
					>
				{/if}
				{#if canEditAccount}
					<MenuItem class="act-picture" icon={ICONS.upload} onselect={() => pictureInput?.click()}
						>{hasPicture ? t('account.picture_change') : t('account.picture_choose')}</MenuItem
					>
					{#if hasPicture}
						<MenuItem class="act-picture-remove" icon={ICONS.delete} onselect={() => void changePicture(true)}
							>{t('account.picture_remove')}</MenuItem
						>
					{/if}
				{/if}
				{#if canEditAccount && may.release_directory_entry && p.user.identity_source === 'ldap' && p.user.status === 'disabled'}
					<MenuItem class="act-release" icon={ICONS.unlink} onselect={() => void releaseEntry()}
						>{t('users.release_entry_menu')}</MenuItem
					>
				{/if}
				{#if canEditAccount && may.release_directory_entry}
					<MenuItem
						class="act-source"
						icon={ICONS.link}
						haspopup="dialog"
						onselect={() => (sourceOpen = true)}>{t('users.source_menu')}</MenuItem
					>
				{/if}
				{#if canManageSignIn && p.user.second_factor}
					<MenuItem class="act-factor" icon={ICONS.password} onselect={() => void dropFactor()}
						>{t('users.remove_factor_menu')}</MenuItem
					>
				{/if}
				{#if canImpersonate}
					<MenuItem
						class="act-sign-in-as"
						icon={ICONS.user}
						haspopup="dialog"
						onselect={() => (signInAs = true)}>{t('users.sign_in_as_menu')}</MenuItem
					>
				{/if}
				{#if p.extension && (can('status.edit') || can('forwarding.edit') || can('extension.view'))}
					<MenuItem
						class="act-statuses"
						icon={ICONS.settings}
						href={link(`/supervisor/live/statuses/${encodeURIComponent(p.extension.id)}`)}
						>{t('people.all_forwarding_menu')}</MenuItem
					>
				{/if}
				{#if p.extension && canEditExtension}
					<MenuItem
						class="act-extension"
						icon={ICONS.edit}
						haspopup="dialog"
						onselect={() => void openExtension()}>{t('people.extension_more_menu')}</MenuItem
					>
				{/if}
				{#if canAudit}
					<MenuItem
						class="act-audit"
						icon={ICONS.history}
						href={link(`/admin/settings/logs?target_type=account&target_id=${encodeURIComponent(p.user.id)}`)}
						>{t('users.audit_menu')}</MenuItem
					>
				{/if}
			</MenuButton>
			<input
				bind:this={pictureInput}
				type="file"
				class="picture-file"
				accept="image/jpeg,image/png,image/webp,image/gif"
				tabindex="-1"
				aria-hidden="true"
				onchange={() => void changePicture(false)}
			/>
		</div>

		{#if band}
			{@const sendLink =
				(p.reach === 'unreachable' || p.reach === 'no_device') &&
				canManageSignIn &&
				p.user.identity_source === 'local'}
			<div class="band" role="status">
				{#if band.tone === 'warn'}
					<AttentionRow
						tone="warning"
						title={band.title}
						detail={band.text}
						action={sendLink ? t('people.send_link') : undefined}
						onclick={sendLink ? () => void makeLink() : undefined}
					/>
				{:else}
					<Notice title={band.title} message={band.text}>
						{#if p.reach === 'no_extension' && canEditExtension}
							<p class="band-action">
								<Button size="sm" variant="primary" onclick={() => (extensionSheet = { extension: null })}
									>{t('extensions.add')}</Button
								>
							</p>
						{/if}
					</Notice>
				{/if}
			</div>
		{/if}

		{#if addressSetting}
			<Notice tone="danger" role="alert" message={t('api_errors.public_url_required')}>
				<a href={link(addressSetting)}>{t('settings.public_url')}</a>
			</Notice>
		{/if}
		<form id="person-form" onsubmit={save} novalidate>
			<section class="section" aria-labelledby="person-account-title">
				<h2 id="person-account-title" class="section-title">{t('people.section_account')}</h2>
				<div class="rows">
					<div class="row">
						<label for="p-first">{t('users.first_name')}</label>
						<Input
							id="p-first"
							autocomplete="off"
							readonly={!canEditAccount}
							bind:value={values.first_name}
						/>
					</div>
					<div class="row">
						<label for="p-last">{t('users.last_name')}</label>
						<Input id="p-last" autocomplete="off" readonly={!canEditAccount} bind:value={values.last_name} />
					</div>
					<div class="row">
						<label for="p-email">{t('users.email')}</label>
						<span class="inline">
							<Input
								id="p-email"
								type="email"
								autocomplete="off"
								readonly={!canManageSignIn}
								aria-describedby={p.user.email && !p.user.email_confirmed ? 'p-email-unconfirmed' : undefined}
								bind:value={values.email}
							/>
							{#if p.user.email && !p.user.email_confirmed && values.email === p.user.email}
								<span id="p-email-unconfirmed" class="muted">{t('users.email_unconfirmed')}</span>
								{#if canManageSignIn}
									<Button size="sm" busy={actionBusy === 'email'} onclick={() => void confirmAddress()}
										>{t('users.email_mark_confirmed')}</Button
									>
								{/if}
							{/if}
							{#if canEditAccount && !canManageSignIn}
								<span class="muted sign-in-needs-door">{t('api_errors.account_opens_door')}</span>
							{/if}
						</span>
					</div>
					<div class="row">
						<label for="p-language">{t('users.language')}</label>
						<Select
							id="p-language"
							width="medium"
							disabled={!canEditAccount}
							options={languageOptions}
							bind:value={values.language}
						/>
					</div>
					<div class="row">
						<label for="p-zone">{t('users.time_zone')}</label>
						<Select
							id="p-zone"
							width="host"
							disabled={!canEditAccount}
							options={zoneOptions}
							bind:value={values.time_zone}
						/>
					</div>
					{#if p.extension}
						<div class="row">
							<label for="p-number">{t('people.extension')}</label>
							<span class="inline">
								<Input
									id="p-number"
									class="short"
									inputmode="numeric"
									autocomplete="off"
									readonly={!canEditExtension}
									bind:value={values.number}
								/>
								<span class="muted"
									>{directLine ? t('people.direct', { number: directLine }) : t('people.no_direct')}</span
								>
							</span>
						</div>
						{#if departmentOptions.length > 1}
							<div class="row">
								<label for="p-dept">{t('users.department')}</label>
								<Select
									id="p-dept"
									width="medium"
									disabled={!canEditExtension}
									options={departmentOptions}
									bind:value={values.department_id}
								/>
							</div>
						{/if}
						<div class="row">
							<label for="p-caller">{t('extensions.caller_id')}</label>
							<Select
								id="p-caller"
								width="medium"
								disabled={!canEditExtension}
								options={callerOptions}
								bind:value={values.caller_id}
							/>
						</div>
					{/if}
				</div>
				{#if extensionError}
					<States kind="error" message={extensionError} onretry={() => void load(true)} />
				{/if}
			</section>

			{#if p.extension && p.devices}
				<DevicesSection extensionId={p.extension.id} devices={p.devices} onchanged={() => void load(true)} />
			{/if}

			{#if values.profile}
				<section class="section" aria-labelledby="person-forwarding-title">
					<h2 id="person-forwarding-title" class="section-title">{t('people.section_forwarding')}</h2>
					<div class="rows">
						<div class="row">
							<label for="p-ring">{t('people.ring_seconds')}</label>
							<span class="inline">
								<Input
									id="p-ring"
									class="short"
									type="number"
									min="0"
									max="600"
									readonly={!canEditForwarding}
									bind:value={values.profile.no_answer_seconds}
								/>
								<span class="muted">{t('people.ring_seconds_hint')}</span>
							</span>
						</div>
						{#each [['no_answer', 'forwarding.when_no_answer'], ['busy', 'forwarding.when_busy'], ['unregistered', 'forwarding.when_unregistered']] as const as [c, key] (c)}
							<div class="row">
								<span class="label">{t(key)}</span>
								{#if canEditForwarding}
									<TargetPicker
										label={values.profile.same[c] ? t(key) : t('people.inside_callers', { what: t(key) })}
										bind:value={values.profile.rules[c].internal}
										{extensions}
										{boxes}
										{places}
										selfId={p.extension?.id ?? ''}
										class="picker no-legend"
									/>
								{:else}
									<span>{t('people.forwarding_read_only')}</span>
								{/if}
							</div>
							{#if !values.profile.same[c] && canEditForwarding}
								<div class="row">
									<span class="label"></span>
									<TargetPicker
										label={t('people.outside_callers', { what: t(key) })}
										bind:value={values.profile.rules[c].external}
										{extensions}
										{boxes}
										{places}
										selfId={p.extension?.id ?? ''}
										class="picker no-legend"
									/>
								</div>
							{/if}
						{/each}
					</div>
				</section>
			{:else if forwardingError}
				<section class="section" aria-labelledby="person-forwarding-title">
					<h2 id="person-forwarding-title" class="section-title">{t('people.section_forwarding')}</h2>
					<States kind="error" message={forwardingError} onretry={() => void load(true)} />
				</section>
			{/if}

			{#if box}
				<section class="section" aria-labelledby="person-voicemail-title">
					<h2 id="person-voicemail-title" class="section-title">{t('people.section_voicemail')}</h2>
					<div class="rows">
						<div class="row">
							<span class="label">
								{t('people.voicemail_box')}
								{#if !session.impersonation}<span class="muted"
										>{t('people.voicemail_counts', {
											new: String(box.new_messages),
											total: String(box.total_messages)
										})}</span
									>{/if}
							</span>
							<Switch
								label={values.box_enabled ? t('common.on') : t('common.off')}
								disabled={!canEditBox}
								bind:checked={values.box_enabled}
							/>
						</div>
						<div class="row">
							<span class="label">
								{t('people.voicemail_mail')}
								<span class="muted">{box.mail_address || p.user.email || t('people.no_address')}</span>
							</span>
							<Switch
								label={values.box_mail ? t('common.on') : t('common.off')}
								disabled={!canEditBox || !!session.impersonation}
								bind:checked={values.box_mail}
							/>
						</div>
					</div>
					<a class="quiet-link" href={link(`/phone/voicemail/manage?box=${encodeURIComponent(box.id)}`)}
						>{t('people.voicemail_open')}</a
					>
				</section>
			{:else if boxError}
				<section class="section" aria-labelledby="person-voicemail-title">
					<h2 id="person-voicemail-title" class="section-title">{t('people.section_voicemail')}</h2>
					<States kind="error" message={boxError} onretry={() => void load(true)} />
				</section>
			{/if}

			{#if canEditAccount || (p.extension && canEditExtension) || canEditForwarding || canEditBox}
				<SaveBar label={t('users.save')} {dirty} {busy} {status} />
			{/if}
		</form>

		{#if ownNumbers.length}
			<section class="section" aria-labelledby="person-fax-title">
				<h2 id="person-fax-title" class="section-title">{t('fax.section')}</h2>
				<FaxSwitch
					class="person-fax"
					label={t(ownNumbers.length === 1 ? 'fax.switch_person_label_one' : 'fax.switch_person_label_other')}
					value={personFax}
					editable={canWrite('number.edit')}
					covers={formatWords(ownNumbers.map((d) => phoneText(d.number)))}
					turnOn={async () => {
						const r = keepFax(await setPersonFax(p.user.id));
						if (!r) throw new Error(t('fax.action_failed'));
						return r;
					}}
					turnOff={async () => {
						keepFax(await removePersonFax(p.user.id));
					}}
				/>
			</section>
		{/if}

		{#if !self}
			<InvitationsSection
				user={p.user}
				canEdit={canEditAccount}
				canInvite={canManageSignIn}
				{inviteRequest}
			/>
		{/if}

		<AccessSection user={p.user} {departments} {self} onchanged={() => void load(true)} />

		{#if canEditAccount && !self}
			<PasskeysSection user={p.user} mayDropFactor={canManageSignIn} onchanged={() => void load(true)} />
		{/if}

		{#if canEditAccount || canDeleteAccount || (p.extension && (canEditExtension || canDeleteExtension))}
			<DangerZone
				title={t('users.danger_title')}
				rows={[
					...(p.extension && canEditExtension
						? [
								p.extension.enabled
									? {
											title: t('extensions.disable'),
											consequence: t('people.extension_off_consequence'),
											action: t('extensions.disable'),
											busy: actionBusy === 'extension',
											onclick: () => void setExtensionEnabled(false)
										}
									: {
											title: t('extensions.enable'),
											consequence: t('people.extension_on_consequence'),
											action: t('extensions.enable'),
											busy: actionBusy === 'extension',
											onclick: () => void setExtensionEnabled(true)
										}
							]
						: []),
					...(p.extension && canDeleteExtension
						? [
								{
									title: t('extensions.delete'),
									consequence: t('people.extension_delete_consequence'),
									action: t('extensions.delete'),
									busy: actionBusy === 'delete-extension',
									onclick: () => void removeExtension()
								}
							]
						: []),
					...(canEditAccount
						? [
								p.user.status === 'active'
									? {
											title: t('users.disable'),
											consequence: t('users.disable_consequence'),
											action: t('users.disable_menu'),
											busy: actionBusy === 'status',
											onclick: () => void setDisabled(true)
										}
									: {
											title: t('users.enable'),
											consequence: t('users.enable_consequence'),
											action: t('users.enable'),
											busy: actionBusy === 'status',
											onclick: () => void setDisabled(false)
										}
							]
						: []),
					...(canDeleteAccount
						? [
								{
									title: t('users.delete'),
									consequence: t('users.delete_consequence'),
									action: t('users.delete_menu'),
									busy: actionBusy === 'delete',
									onclick: () => void removeAccount()
								}
							]
						: [])
				]}
			/>
		{/if}
	</div>

	{#if extensionSheet}
		<ExtensionSheet
			extension={extensionSheet.extension}
			{departments}
			account={{ id: p.user.id, display_name: p.user.display_name }}
			department={p.user.memberships.find((m) => holdsIn('extension.edit', m.department_id))?.department_id}
			onclose={() => {
				extensionSheet = null;
				// The sheet sets the numbers that lead to the extension last
				void loadDIDs();
			}}
			onsaved={() => void load(true)}
		/>
	{/if}
	{#if sourceOpen}
		<SignInSourceSheet user={p.user} onclose={() => (sourceOpen = false)} onsaved={() => void load(true)} />
	{/if}

	{#if signInAs}
		<SignInAsDialog user={p.user} onclose={() => (signInAs = false)} />
	{/if}
	{#if passwordLink}
		<Dialog
			class="password-link-dialog"
			title={t('users.password_link_title')}
			onclose={() => (passwordLink = null)}
		>
			<PasswordLinkView link={passwordLink} name={p.user.display_name} email={p.user.email} />
			{#snippet footer()}
				<Button variant="primary" onclick={() => (passwordLink = null)}>{t('users.done')}</Button>
			{/snippet}
		</Dialog>
	{/if}
	<StepUpHost />
{/if}

<style>
	.person-page {
		max-width: 720px;
	}
	.back {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		margin-bottom: 16px;
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 500;
		text-decoration: none;
	}
	.back:hover {
		color: var(--np-ink);
	}
	.head {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		align-items: center;
		gap: 14px;
		margin-bottom: 16px;
	}
	.head h1 {
		margin: 0;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 12px;
		margin: 4px 0 0;
		color: var(--np-ink-2);
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	.band {
		margin-bottom: 8px;
	}
	.band-action {
		margin: 8px 0 0;
	}
	.person-page :global(.section-title) {
		margin: 0;
		padding-bottom: 8px;
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 600;
	}
	/* Rows hang their hairlines out by the row padding, as the tables
	   below do, so the page keeps one left edge for its text */
	.rows {
		margin-inline: calc(-1 * var(--row-pad-x));
		border-top: 1px solid var(--np-line);
	}
	.person-page :global(.section) {
		margin-top: 28px;
	}
	.person-page :global(.section-head) {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 8px 16px;
		margin-inline: calc(-1 * var(--row-pad-x));
		padding-inline: var(--row-pad-x);
		border-bottom: 1px solid var(--np-line);
	}
	.person-page :global(.section-head .section-title) {
		padding: 8px 0;
	}
	/* The row names the rule; the picker's own legend stays for screen readers */
	.row :global(.no-legend .target-label) {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}
	.row {
		display: grid;
		grid-template-columns: minmax(10rem, 15rem) minmax(0, 1fr);
		align-items: center;
		gap: 8px 24px;
		min-height: 50px;
		padding: 7px var(--row-pad-x);
		border-bottom: 1px solid var(--np-line);
	}
	.row > label,
	.row > .label {
		display: grid;
		gap: 2px;
		font-size: 14px;
		font-weight: 500;
	}
	.inline {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 12px;
	}
	.inline :global(.short) {
		width: 8.5rem;
	}
	.muted {
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 400;
	}
	.quiet-link {
		display: inline-block;
		margin-top: 10px;
		color: var(--np-blue-ink);
		font-size: 13px;
	}
	@media (max-width: 640px) {
		.row {
			grid-template-columns: 1fr;
		}
		.head {
			grid-template-columns: auto minmax(0, 1fr);
		}
		.head :global(.more-actions) {
			grid-column: 1 / -1;
			justify-self: start;
		}
	}
	.picture-file {
		display: none;
	}
</style>
