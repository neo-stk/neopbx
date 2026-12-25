<!--
  Make an extension a door station (door.edit), or change it: the code
  the station opens on (typed, never shown), the key people press in the
  call, who may open it, and the camera. What most doors leave alone (how
  the code is sent, a mobile that opens it too) is under More.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { DOOR_KEYS, cameraCertificate, saveDoor, type Door, type DoorInput } from '#lib/api/doors.ts';
	import type { ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		extension: { id: string; name: string };
		/** null makes the extension a door */
		door: Door | null;
		/** The extensions the reader sees, this one left out */
		extensions: ExtensionChoice[];
		onclose: () => void;
		onsaved: (d: Door) => void;
	}

	/** An example of a camera's address */
	const PICTURE = 'http://192.168.1.20/snapshot.jpg';

	const secure = (url: string) => /^https:/i.test(url.trim());

	let { extension, door, extensions, onclose, onsaved }: Props = $props();
	const adding = untrack(() => door === null);

	const form = createForm({
		initial: untrack(() => ({
			code: '',
			open_key: door?.open_key ?? '#',
			tones: door?.tones ?? ('rfc4733' as Door['tones']),
			outside: door?.outside ?? false,
			camera_url: door?.camera_url ?? '',
			camera_user: door?.camera_user ?? '',
			camera_password: '',
			camera_certificate: door?.camera_certificate ?? '',
			people: door?.people.map((p) => p.extension_id) ?? []
		})),
		validate: (v) => ({
			code:
				v.code === '' && door?.has_code
					? undefined
					: /^[0-9*#]{1,8}$/.test(v.code)
						? undefined
						: t('api_errors.door_code_invalid'),
			camera_url:
				v.camera_url.trim() === '' || /^https?:\/\/[^\s@]+$/.test(v.camera_url.trim())
					? undefined
					: t('api_errors.door_camera_invalid'),
			camera_certificate:
				!secure(v.camera_url) || /^([0-9a-f]{64})?$/i.test(v.camera_certificate.replace(/[\s:]/g, ''))
					? undefined
					: t('api_errors.door_camera_certificate_invalid')
		}),
		submit: async (v) => {
			const body: DoorInput = {
				open_key: v.open_key,
				tones: v.tones,
				outside: v.outside,
				camera_url: v.camera_url.trim(),
				camera_user: v.camera_user.trim(),
				people: v.people
			};
			if (v.code) body.code = v.code;
			if (v.camera_password) body.camera_password = v.camera_password;
			// Left out it goes with the old camera's address
			const certificate = secure(v.camera_url) ? v.camera_certificate.trim() : '';
			if (certificate !== (door?.camera_certificate ?? '')) body.camera_certificate = certificate;
			onsaved(await withStepUp(() => saveDoor(extension.id, body)));
			onclose();
		}
	});

	const keyOptions = DOOR_KEYS.map((k) => ({ value: k, label: k }));
	const toneOptions = $derived([
		{ value: 'rfc4733' as const, label: t('doors.tones_rtp') },
		{ value: 'info' as const, label: 'SIP INFO' }
	]);

	let search = $state('');
	const people = $derived(
		extensions
			.filter((x) => {
				const q = search.trim().toLowerCase();
				return (
					!q ||
					x.number.startsWith(q) ||
					x.name.toLowerCase().includes(q) ||
					!!x.account_name?.toLowerCase().includes(q)
				);
			})
			.map((x) => ({
				value: x.id,
				title: t('parking.extension_option', { number: x.number, name: x.name }),
				description: x.account_name && x.account_name !== x.name ? x.account_name : undefined
			}))
	);
	// A camera at another address does not get the password of the old one
	const cameraMoved = $derived(form.values.camera_url.trim() !== (door?.camera_url ?? ''));

	let taking = $state(false);
	let takeError = $state('');

	/** Fills in the certificate the camera shows now, for the person to compare and save */
	async function take() {
		taking = true;
		takeError = '';
		try {
			form.values.camera_certificate = await withStepUp(() =>
				cameraCertificate(extension.id, form.values.camera_url.trim())
			);
		} catch (err) {
			takeError = failureText(err, t('api_errors.door_camera_no_certificate')) ?? '';
		} finally {
			taking = false;
		}
	}
</script>

<Sheet
	class="door-sheet"
	title={t(adding ? 'doors.add_title' : 'doors.edit_title', { name: extension.name })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('doors.code')}
			hint={t('doors.code_hint')}
			error={form.errors.code}
			width="short"
			required={!door?.has_code}
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					type="password"
					autocomplete="off"
					placeholder={door?.has_code ? t('doors.kept') : ''}
					bind:value={form.values.code}
				/>{/snippet}
		</Field>
		<Field label={t('doors.key')} width="short">
			{#snippet children(f)}<Select {...f} options={keyOptions} bind:value={form.values.open_key} />{/snippet}
		</Field>

		<FormSection title={t('doors.people')}>
			{#if extensions.length > 8}
				<SearchField label={t('doors.people_search')} bind:value={search} />
			{/if}
			<div class="people">
				<ChoiceList
					type="checkbox"
					label={t('doors.people')}
					choices={people}
					bind:selected={form.values.people}
				/>
			</div>
			{#if door?.other_people}
				<p class="note">{t('doors.other_people', { count: door.other_people })}</p>
			{/if}
		</FormSection>

		<FormSection title={t('doors.camera')}>
			<Field label={t('doors.camera_url')} error={form.errors.camera_url}>
				{#snippet children(f)}<Input
						{...f}
						type="url"
						autocomplete="off"
						placeholder={PICTURE}
						bind:value={form.values.camera_url}
					/>{/snippet}
			</Field>
			{#if form.values.camera_url.trim()}
				<Field label={t('doors.camera_user')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							bind:value={form.values.camera_user}
						/>{/snippet}
				</Field>
				<Field label={t('doors.camera_password')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							placeholder={door?.has_camera_password && !cameraMoved ? t('doors.kept') : ''}
							bind:value={form.values.camera_password}
						/>{/snippet}
				</Field>
				{#if secure(form.values.camera_url)}
					<Field
						label={t('doors.camera_certificate')}
						hint={t('doors.camera_certificate_hint')}
						error={form.errors.camera_certificate || takeError}
					>
						{#snippet children(f)}<Input
								{...f}
								autocomplete="off"
								spellcheck="false"
								bind:value={form.values.camera_certificate}
							/>{/snippet}
					</Field>
					{#if door?.camera_changed_at && form.values.camera_certificate === door.camera_certificate}
						<p class="changed">
							{t('doors.camera_changed', { time: formatDateTime(door.camera_changed_at) })}
						</p>
					{/if}
					<div class="take">
						<Button class="take-certificate" size="sm" busy={taking} onclick={() => void take()}
							>{t('doors.camera_certificate_take')}</Button
						>
					</div>
				{/if}
			{/if}
		</FormSection>

		<Disclosure title={t('doors.more')} level={3} open={door?.tones === 'info' || door?.outside}>
			<Field label={t('doors.tones')} hint={t('doors.tones_hint')} width="medium">
				{#snippet children(f)}<Select {...f} options={toneOptions} bind:value={form.values.tones} />{/snippet}
			</Field>
			<Checkbox
				label={t('doors.outside')}
				hint={t('doors.outside_hint')}
				bind:checked={form.values.outside}
			/>
		</Disclosure>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('doors.save')}</Button>
	{/snippet}
</Sheet>

<style>
	.people {
		max-height: 18rem;
		overflow-y: auto;
	}
	.changed {
		margin: 0;
	}
	/* Its text on the fields' edge */
	.take {
		margin-inline-start: calc(var(--space-2) * -1);
	}
	.note {
		margin: var(--space-3) 0 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
