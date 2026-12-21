<!--
  Add a person: one sheet that makes the account, the extension, the desk
  phone's device and the voicemail box, and ends with what the person
  needs to start (docs/people.md).

  One request makes it all or nothing (POST /api/people): the account
  (account.create) with first and last name, address, a username taken
  from the address or the name, the department and the role there; the
  extension (extension.edit), the next free number of the department
  (GET /api/numbers/free) linked to the account; a desk phone on it
  (device.edit, after a step-up) when the person takes calls there; and
  the voicemail box the extension gets, switched off when asked
  (voicemail.edit). A part the server refuses, or a step-up that is
  cancelled, makes nothing, so no account stays without its extension
  or desk phone. A part the admin may not make (a desk phone without
  device.edit, voicemail off without voicemail.edit) is left out and named
  at the end. Without a password the server answers a one-time link to
  set one, mailed to the address when the server can send mail. The apps:
  the person signs in themselves (admins cannot enrol another person's
  app, docs/app-sign-in.md).

  The extension's number is checked with the server first
  (POST /api/extensions/bulk/check), so a number that is taken, outside the
  department's range or not allowed shows at the field.
  The second step offers, for a person who gets the apps, Invite to the app:
  one code that sets up the app and lets them choose their own password
  (POST /api/users/{id}/app-invitations after a step-up, InvitationCard),
  with the password link below it for a browser; a person without the apps
  gets the password link as a QR code and as text. Then the desk phone's
  steps.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { passwordHint, passwordProblem } from '#lib/account/password-rules.ts';
	import type { Department } from '#lib/api/departments.ts';
	import { checkExtensions, freeNumbers } from '#lib/api/extensions.ts';
	import { addPerson, type NewPersonExtension } from '#lib/api/people.ts';
	import {
		createAppInvitation,
		type AppInvitationCreated,
		type PasswordLink,
		type User
	} from '#lib/api/users.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { assignableRoles, roleName } from '#lib/people/people.ts';
	import { suggestUsername } from '#lib/people/add-person.ts';
	import { mailAddressSetting } from '#lib/people/mail-address.ts';
	import InvitationCard from '#lib/people/InvitationCard.svelte';
	import PasswordLinkView from '#lib/people/PasswordLinkView.svelte';
	import { roleList } from '#lib/people/roles-cache.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite, departmentsWith, holdsIn, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import QR from '#lib/ui/QR.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import ShowWhen from '#lib/ui/ShowWhen.svelte';
	import Steps from '#lib/ui/Steps.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';

	interface Props {
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (user: User) => void;
	}

	let { departments, onclose, onsaved }: Props = $props();

	// The departments the person may add an account to: of the list when
	// they may read it, else their own (the bootstrap's grants, #150). With
	// account.create everywhere and no list the server takes the default one
	const choices = $derived(
		departments.length > 0
			? departments.filter((d) => holdsIn('account.create', d.id))
			: departmentsWith('account.create').map((d) => ({ ...d, is_default: false }))
	);

	type Devices = 'apps' | 'desk' | 'both';

	const canExtension = canWrite('extension.edit');
	const canDevice = canWrite('device.edit');
	const canVoicemail = canWrite('voicemail.edit');

	$effect(() => {
		untrack(() => void roleList.load());
	});

	const roles = $derived(
		assignableRoles(roleList.list, { role: session.user?.role ?? '', isOwner: session.isOwner })
	);
	const roleOptions = $derived(
		roles.map((r) => ({ value: r.key, label: roleName(r.key, roleList.list, t) }))
	);
	const departmentOptions = $derived(choices.map((d) => ({ value: d.id, label: d.name })));

	let addressSetting = $state('');
	const form = createForm({
		initial: untrack(() => ({
			first_name: '',
			last_name: '',
			email: '',
			mail: true,
			username: '',
			department_id: choices.find((d) => d.is_default)?.id ?? choices[0]?.id ?? '',
			number: '',
			role: 'user',
			devices: 'apps' as Devices,
			voicemail: true,
			sign_in: 'link' as 'link' | 'password',
			password: ''
		})),
		validate: (v): Record<string, string | undefined> => ({
			first_name: v.first_name.trim() || v.last_name.trim() ? undefined : t('people.name_required'),
			email: v.email && !v.email.includes('@') ? t('users.email_invalid') : undefined,
			username:
				v.username.trim() || suggestUsername(v.email, v.first_name, v.last_name)
					? undefined
					: t('users.username_required'),
			number:
				!canExtension || /^[1-9][0-9]{1,7}$/.test(v.number.trim())
					? undefined
					: t('extensions.number_invalid'),
			password: v.sign_in === 'password' ? passwordProblem(v.password, session.passwordPolicy) : undefined
		}),
		submit: async (v) => {
			addressSetting = '';
			const name = `${v.first_name.trim()} ${v.last_name.trim()}`.trim();
			// A number the server would refuse stops here, before the account exists
			if (canExtension) {
				const check = await checkExtensions([
					{ number: v.number.trim(), name, department_id: v.department_id || undefined }
				]);
				const verdict = check.items[0];
				if (verdict && !verdict.ok)
					throw new FormError(verdict.error || t('people.extension_failed'), 'number');
			}
			const problems: string[] = [];
			let extension: NewPersonExtension | undefined;
			if (canExtension) {
				const desk = v.devices !== 'apps';
				if (desk && !canDevice) problems.push(t('people.device_not_allowed'));
				if (!v.voicemail && !canVoicemail) problems.push(t('people.voicemail_not_allowed'));
				extension = {
					number: v.number.trim(),
					desk_phone: desk && canDevice,
					...(desk && canDevice ? { desk_phone_name: t('people.desk_phone_name') } : {}),
					...(canVoicemail ? { voicemail: v.voicemail } : {})
				};
			}
			const body = {
				username: v.username.trim() || suggestUsername(v.email, v.first_name, v.last_name),
				first_name: v.first_name.trim(),
				last_name: v.last_name.trim(),
				email: v.email.trim(),
				...(v.sign_in === 'link' && !v.mail ? { send_mail: false } : {}),
				department_id: v.department_id || choices[0]?.id || '',
				role: v.role,
				...(v.sign_in === 'password' ? { password: v.password } : {}),
				...(extension ? { extension } : {})
			};
			// A desk phone hands out a SIP login: the server asks for the password first
			const answer = await (
				extension?.desk_phone ? withStepUp(() => addPerson(body)) : addPerson(body)
			).catch((error) => {
				addressSetting = mailAddressSetting(error);
				throw error;
			});
			onsaved(answer.user);
			const out: Done = {
				user: answer.user,
				link: answer.password_link,
				number: answer.extension?.number ?? '',
				devices: v.devices,
				voicemail: v.voicemail || !canVoicemail,
				problems
			};
			done = out;
		}
	});

	interface Done {
		user: User;
		link: PasswordLink | null;
		number: string;
		devices: Devices;
		voicemail: boolean;
		problems: string[];
	}
	let done = $state.raw<Done | null>(null);

	/* The apps: an invitation sets up the app and the password from one code */
	const canInvite = canWrite('account.edit');
	let invitation = $state.raw<AppInvitationCreated | null>(null);
	let inviteBusy = $state(false);
	let inviteError = $state('');

	async function invite() {
		if (!done) return;
		const user = done.user;
		inviteBusy = true;
		inviteError = '';
		try {
			invitation = await withStepUp(() => createAppInvitation(user.id, 24));
		} catch (err) {
			inviteError = failureText(err, t('people.invite_failed')) ?? '';
		} finally {
			inviteBusy = false;
		}
	}

	const suggested: string = $derived(
		suggestUsername(form.values.email, form.values.first_name, form.values.last_name)
	);

	// The next free number of the department, as the server counts it
	let lastSuggestion = '';
	$effect(() => {
		const dept = form.values.department_id;
		if (!canExtension || !dept) return;
		const ctrl = new AbortController();
		untrack(() => {
			freeNumbers(dept, 1, ctrl.signal).then(
				(numbers) => {
					const next = numbers[0] ?? '';
					// Keep a number the person typed; follow the department otherwise
					if (!form.values.number || form.values.number === lastSuggestion) form.values.number = next;
					lastSuggestion = next;
				},
				() => {}
			);
		});
		return () => ctrl.abort();
	});

	const departmentName = $derived(choices.find((d) => d.id === form.values.department_id)?.name ?? '');

	const deviceChoices = $derived([
		{ value: 'apps' as Devices, title: t('people.devices_apps'), description: t('people.devices_apps_hint') },
		{ value: 'desk' as Devices, title: t('people.devices_desk'), description: t('people.devices_desk_hint') },
		{ value: 'both' as Devices, title: t('people.devices_both'), description: t('people.devices_both_hint') }
	]);
	const signInChoices = $derived([
		{ value: 'link' as const, title: t('users.sign_in_link'), description: t('users.sign_in_link_hint') },
		{
			value: 'password' as const,
			title: t('users.sign_in_password'),
			description: t('users.sign_in_password_hint'),
			controls: 'person-password-field'
		}
	]);

	const title = $derived(done ? t('people.ready_title', { name: done.user.display_name }) : t('people.add'));
</script>

<Sheet
	class="add-person-sheet"
	{title}
	status={done ? undefined : form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	{#if done}
		<div class="done">
			{#if done.number}
				<Notice
					tone="ok"
					title={t('people.ready_extension', { number: done.number })}
					message={t(done.voicemail ? 'people.ready_summary_vm' : 'people.ready_summary', {
						department: departmentName
					})}
				/>
			{:else}
				<Notice tone="ok" title={t('people.ready_account')} />
			{/if}
			{#each done.problems as problem (problem)}
				<Notice tone="warning" message={problem} />
			{/each}

			{#if done.devices !== 'desk'}
				<section class="part" aria-labelledby="ready-apps">
					<h3 id="ready-apps">{t('people.ready_apps_title')}</h3>
					{#if done.link && invitation}
						<InvitationCard created={invitation} name={done.user.display_name} email={done.user.email} />
					{:else if done.link && canInvite}
						<p>{t('people.ready_invite_hint')}</p>
						{#if inviteError}<Notice tone="danger" message={inviteError} />{/if}
						<div>
							<Button class="ready-invite" variant="primary" busy={inviteBusy} onclick={() => void invite()}
								>{t('people.invite_title')}</Button
							>
						</div>
						<p class="or-link">{t('people.ready_invite_or_link')}</p>
						<PasswordLinkView link={done.link} name={done.user.display_name} email={done.user.email} />
					{:else if done.link}
						<div class="qr-card">
							<QR
								text={done.link.url}
								label={t('people.ready_qr_label', { name: done.user.display_name })}
								size={148}
							/>
							<div class="qr-copy">
								<p>{t('people.ready_apps_link')}</p>
								<PasswordLinkView link={done.link} name={done.user.display_name} email={done.user.email} />
							</div>
						</div>
					{:else}
						<p>{t('people.ready_apps_password', { username: done.user.username })}</p>
					{/if}
				</section>
			{/if}
			{#if done.devices !== 'apps' && done.number}
				<section class="part" aria-labelledby="ready-desk">
					<h3 id="ready-desk">{t('people.ready_desk_title')}</h3>
					<Steps
						items={[
							t('people.ready_desk_1'),
							t('people.ready_desk_2'),
							t('people.ready_desk_3', { number: done.number })
						]}
					/>
					<a class="desk-link" href={link('/admin/devices')}>{t('server.nav.desk_phones')}</a>
				</section>
			{/if}
		</div>
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<div class="pair">
				<Field label={t('users.first_name')} error={form.errors.first_name}>
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							data-autofocus
							bind:value={form.values.first_name}
						/>{/snippet}
				</Field>
				<Field label={t('users.last_name')}>
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							bind:value={form.values.last_name}
						/>{/snippet}
				</Field>
			</div>
			<Field label={t('users.email')} error={form.errors.email}>
				{#snippet children(f)}<Input
						{...f}
						type="email"
						autocomplete="off"
						bind:value={form.values.email}
					/>{/snippet}
			</Field>
			<Field label={t('users.username')} hint={t('people.username_hint')} error={form.errors.username}>
				{#snippet children(f)}<Input
						{...f}
						autocomplete="off"
						spellcheck="false"
						placeholder={suggested}
						bind:value={form.values.username}
					/>{/snippet}
			</Field>
			<div class="pair">
				{#if departmentOptions.length > 1}
					<Field label={t('users.department')}>
						{#snippet children(f)}<Select
								{...f}
								options={departmentOptions}
								bind:value={form.values.department_id}
							/>{/snippet}
					</Field>
				{/if}
				{#if canExtension}
					<Field
						label={t('people.extension')}
						hint={departmentName ? t('people.extension_hint', { department: departmentName }) : undefined}
						error={form.errors.number}
					>
						{#snippet children(f)}<Input
								{...f}
								inputmode="numeric"
								autocomplete="off"
								bind:value={form.values.number}
							/>{/snippet}
					</Field>
				{/if}
			</div>
			<Field label={t('users.role')}>
				{#snippet children(f)}<Select {...f} options={roleOptions} bind:value={form.values.role} />{/snippet}
			</Field>
			{#if canExtension}
				<fieldset class="group">
					<legend>{t('people.devices_label')}</legend>
					<ChoiceList
						type="radio"
						label={t('people.devices_label')}
						name="person-devices"
						choices={deviceChoices}
						bind:value={form.values.devices}
					/>
				</fieldset>
				<Switch
					label={t('people.voicemail')}
					hint={t('people.voicemail_hint')}
					bind:checked={form.values.voicemail}
				/>
			{/if}
			<fieldset class="group">
				<legend>{t('users.section_sign_in')}</legend>
				<ChoiceList
					type="radio"
					label={t('users.section_sign_in')}
					name="person-sign-in"
					choices={signInChoices}
					bind:value={form.values.sign_in}
				/>
				{#if form.values.sign_in === 'link' && form.values.email.trim() && session.mailReady}
					<Switch
						label={t('people.invite_mail', { email: form.values.email.trim() })}
						hint={t('people.invite_mail_hint')}
						bind:checked={form.values.mail}
					/>
					{#if addressSetting && form.values.mail}
						<a href={link(addressSetting)}>{t('settings.public_url')}</a>
					{/if}
				{/if}
				<ShowWhen id="person-password-field" when={form.values.sign_in === 'password'}>
					<Field
						label={t('users.password')}
						hint={passwordHint(session.passwordPolicy)}
						error={form.errors.password}
					>
						{#snippet children(f)}<Input
								{...f}
								type="password"
								autocomplete="new-password"
								bind:value={form.values.password}
							/>{/snippet}
					</Field>
				</ShowWhen>
			</fieldset>
		</form>
	{/if}
	{#snippet footer()}
		{#if done}
			<Button variant="primary" onclick={onclose}>{t('users.done')}</Button>
		{:else}
			<Button class="sheet-footer-start" variant="ghost" onclick={onclose}>{t('common.cancel')}</Button>
			<Button class="create-person" variant="primary" type="submit" form={form.id} busy={form.busy}
				>{t('people.create')}</Button
			>
		{/if}
	{/snippet}
</Sheet>
<StepUpHost />

<style>
	form,
	.done {
		display: flex;
		flex-direction: column;
		gap: var(--space-4, 16px);
	}
	.pair {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
		gap: var(--space-4, 16px);
	}
	.group {
		display: flex;
		flex-direction: column;
		gap: var(--space-2, 8px);
		margin: 0;
		padding: 0;
		border: 0;
	}
	.group legend {
		margin-bottom: var(--space-2, 8px);
		padding: 0;
		font-weight: var(--strong);
	}
	.part h3 {
		margin: 0 0 var(--space-2, 8px);
		font-size: 14px;
	}
	.part p {
		margin: 0;
	}
	.qr-card {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr);
		align-items: start;
		gap: 16px;
	}
	.qr-copy {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 10px;
		min-width: 0;
	}
	.desk-link {
		display: inline-block;
		margin-top: 8px;
		color: var(--np-blue-ink);
	}
	@media (max-width: 480px) {
		.qr-card {
			grid-template-columns: 1fr;
			justify-items: center;
		}
	}
</style>
