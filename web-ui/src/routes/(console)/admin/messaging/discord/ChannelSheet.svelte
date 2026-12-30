<!--
  Set up or change a Discord channel people can dial: the bot's server and
  voice channel, its number and name, who gets in from inside (the
  permission discord.use in the departments it lets in) and from outside
  (people's own mobile numbers, a list of numbers, a PIN), the longest
  call, what callers hear and what happens in Discord: the message about a
  call, who may press its buttons, and the sounds.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import type { Department } from '#lib/api/departments.ts';
	import {
		createChannel,
		listRoles,
		listServers,
		listVoiceChannels,
		soundPath,
		updateChannel,
		type DiscordChannel,
		type DiscordRole,
		type DiscordServer,
		type DiscordVoiceChannel
	} from '#lib/api/discord.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		channelForm,
		channelInput,
		roleOptions,
		voiceLabel,
		type ChannelForm
	} from '#lib/discord/discord.ts';
	import AnnouncementPicker from '#lib/announcements/AnnouncementPicker.svelte';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import MusicClassPicker from '#lib/media/MusicClassPicker.svelte';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Radio from '#lib/ui/Radio.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { ICONS } from '#lib/util/display.ts';

	let {
		channel,
		departments,
		onclose,
		onsaved
	}: {
		channel: DiscordChannel | null;
		departments: Department[];
		onclose: () => void;
		onsaved: (c: DiscordChannel, added: boolean) => void;
	} = $props();

	// The sheet starts from the channel it opened with; a later change of
	// the props does not reset what the admin typed.
	// svelte-ignore state_referenced_locally
	const adding = channel === null;
	const mine = $derived(startDepartments('discord.edit', departments));
	const ownerOptions = $derived(
		(adding ? mine.list : departments).map((d) => ({ value: d.id, label: d.name }))
	);
	// svelte-ignore state_referenced_locally
	let form = $state<ChannelForm>(channelForm(channel, ''));
	const effectiveDepartment = $derived(
		form.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '')
	);
	let servers = $state.raw<DiscordServer[]>([]);
	let voice = $state.raw<DiscordVoiceChannel[]>([]);
	let roles = $state.raw<DiscordRole[] | null>(null);
	let serversLoaded = $state(false);
	let busy = $state(false);
	let status = $state('');
	const said = (err: unknown) =>
		err instanceof ApiError && err.message ? err.message : t('discord.action_failed');

	$effect(() => {
		const ctrl = new AbortController();
		listServers(ctrl.signal).then(
			(list) => {
				servers = list;
				serversLoaded = true;
				if (!form.server && list[0]) form.server = `${list[0].bot_id}/${list[0].id}`;
			},
			(err: unknown) => {
				if (!ctrl.signal.aborted) status = said(err);
			}
		);
		return () => ctrl.abort();
	});

	$effect(() => {
		const [bot, guild] = form.server.split('/');
		voice = [];
		roles = null;
		status = '';
		if (!bot || !guild) return;
		const ctrl = new AbortController();
		listRoles(bot, guild, ctrl.signal).then(
			(list) => (roles = list),
			() => (roles = [])
		);
		listVoiceChannels(bot, guild, ctrl.signal).then(
			(list) => {
				voice = list;
				if (!list.some((c) => c.id === form.channel_id)) {
					const free = list.find((c) => !c.hidden && (!c.configured_id || c.configured_id === channel?.id));
					form.channel_id = free?.id ?? '';
				}
			},
			(err: unknown) => {
				if (!ctrl.signal.aborted) status = said(err);
			}
		);
		return () => ctrl.abort();
	});

	const serverOptions = $derived(
		servers.map((s) => ({
			value: `${s.bot_id}/${s.id}`,
			label: t('discord.server_of_bot', { server: s.name, bot: s.bot_name })
		}))
	);
	const voiceOptions = $derived(
		voice.map((c) => ({
			value: c.id,
			label: voiceLabel(c, t),
			disabled: c.hidden || (!!c.configured_id && c.configured_id !== channel?.id)
		}))
	);

	const guild = $derived(form.server.split('/')[1] ?? '');
	const SOUNDS = [
		{ sound: 'join', field: 'sound_join' },
		{ sound: 'leave', field: 'sound_leave' },
		{ sound: 'ring', field: 'sound_ring' }
	] as const;

	function toggleDepartment(id: string, on: boolean) {
		form.inside_department_ids = on
			? [...form.inside_department_ids, id]
			: form.inside_department_ids.filter((d) => d !== id);
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		status = '';
		try {
			const body = channelInput({ ...form, department_id: effectiveDepartment });
			if (!effectiveDepartment) delete body.department_id;
			const saved = channel ? await updateChannel(channel.id, body) : await createChannel(body);
			onsaved(saved, !channel);
		} catch (err) {
			status = said(err);
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	title={channel ? t('discord.edit_title', { name: channel.name }) : t('discord.add_title')}
	{status}
	statusTone="error"
	{onclose}
>
	<form id="discord-channel" onsubmit={save} novalidate>
		<FormSection title={t('discord.section_channel')}>
			{#if serversLoaded && !servers.length}
				<!-- Whoever may not connect a bot has to ask, also for their company's first channel -->
				<p class="note">
					{can('integration.edit')
						? t('discord.no_servers_hint')
						: t('api_errors.not_allowed_server_named', { permission: 'integration.edit' })}
				</p>
			{/if}
			<Field label={t('discord.server')}>
				{#snippet children(f)}<Select
						{...f}
						options={serverOptions}
						bind:value={form.server}
						onchange={() => (form.ping_role = form.control_role = '')}
					/>{/snippet}
			</Field>
			<Field label={t('discord.voice_channel')}>
				{#snippet children(f)}<Select {...f} options={voiceOptions} bind:value={form.channel_id} />{/snippet}
			</Field>
			<Field label={t('discord.name')} hint={t('discord.name_hint')} required>
				{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={form.name} />{/snippet}
			</Field>
			<Field label={t('discord.number')} hint={t('discord.number_hint')} width="short" required>
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						autocomplete="off"
						bind:value={form.number}
					/>{/snippet}
			</Field>
			{#if ownerOptions.length > 1}
				<Field label={t('discord.department')}>
					{#snippet children(f)}<Select
							{...f}
							options={ownerOptions}
							bind:value={() => effectiveDepartment, (id) => (form.department_id = id)}
						/>{/snippet}
				</Field>
			{/if}
		</FormSection>

		<FormSection title={t('discord.section_inside')}>
			<p class="note">{t('discord.inside_note')}</p>
			<Radio name="inside" value="own" label={t('discord.inside_mode_own')} bind:group={form.inside} />
			{#if departments.length > 1}
				<Radio
					name="inside"
					value="departments"
					label={t('discord.inside_mode_departments')}
					bind:group={form.inside}
				/>
				{#if form.inside === 'departments'}
					<div class="departments">
						{#each departments as d (d.id)}
							<Checkbox
								label={d.name}
								checked={form.inside_department_ids.includes(d.id)}
								onchange={(e: Event) => toggleDepartment(d.id, (e.currentTarget as HTMLInputElement).checked)}
							/>
						{/each}
					</div>
				{/if}
				<Radio
					name="inside"
					value="everyone"
					label={t('discord.inside_mode_everyone')}
					bind:group={form.inside}
				/>
			{/if}
		</FormSection>

		<FormSection title={t('discord.section_outside')}>
			<p class="note">{t('discord.outside_note')}</p>
			<Checkbox
				label={t('discord.outside_anyone_label')}
				hint={t('discord.outside_anyone_hint')}
				bind:checked={form.outside_anyone}
			/>
			<Checkbox
				label={t('discord.outside_people_label')}
				hint={t('discord.outside_people_hint')}
				disabled={form.outside_anyone}
				bind:checked={form.outside_people}
			/>
			<Field label={t('discord.callers')} hint={t('discord.callers_hint')}>
				{#snippet children(f)}<Textarea
						{...f}
						rows={3}
						disabled={form.outside_anyone}
						bind:value={form.callers}
					/>{/snippet}
			</Field>
			<Field
				label={t('discord.pin')}
				hint={channel?.has_pin ? t('discord.pin_keep_hint') : t('discord.pin_hint')}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						inputmode="numeric"
						autocomplete="new-password"
						disabled={form.remove_pin}
						bind:value={form.pin}
					/>{/snippet}
			</Field>
			{#if channel?.has_pin}
				<Checkbox label={t('discord.pin_remove')} bind:checked={form.remove_pin} />
			{/if}
		</FormSection>

		<FormSection title={t('discord.fallback')}>
			<Field
				label={t('discord.fallback_to')}
				hint={Number(form.alone_seconds) === 0
					? t('discord.fallback_hint_waits')
					: t('discord.fallback_hint')}
			>
				{#snippet children(f)}<DestinationPicker
						{...f}
						usedBy={form.department_id}
						self={channel && { kind: 'discord_channel', id: channel.id }}
						none={t('discord.fallback_none')}
						bind:value={form.fallback}
					/>{/snippet}
			</Field>
			<Field label={t('discord.alone_seconds')} hint={t('discord.alone_seconds_hint')} width="short">
				{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.alone_seconds} />{/snippet}
			</Field>
		</FormSection>

		<FormSection title={t('discord.section_call')}>
			<Field label={t('discord.max_minutes')} hint={t('discord.max_minutes_hint')} width="short">
				{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.max_minutes} />{/snippet}
			</Field>
		</FormSection>

		<Disclosure title={t('discord.section_hears')}>
			<Field label={t('discord.welcome')}>
				{#snippet children(f)}<AnnouncementPicker
						{...f}
						department={form.department_id}
						choices={[
							{ value: 'standard', label: t('discord.welcome_standard') },
							{ value: 'none', label: t('discord.nothing') }
						]}
						bind:value={form.welcome}
					/>{/snippet}
			</Field>
			<Field label={t('discord.waiting')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: 'music', label: t('discord.waiting_music') },
							{ value: 'ringing', label: t('discord.waiting_ringing') },
							{ value: 'none', label: t('discord.nothing') }
						]}
						bind:value={form.waiting}
					/>{/snippet}
			</Field>
			{#if form.waiting === 'music'}
				<Field label={t('discord.music_class')} width="medium">
					{#snippet children(f)}<MusicClassPicker {...f} bind:value={form.music_class} />{/snippet}
				</Field>
			{/if}
			<Checkbox label={t('discord.mute_hint')} bind:checked={form.mute_hint} />
		</Disclosure>

		<Disclosure title={t('discord.section_discord')}>
			<div class="checks">
				<Checkbox
					label={t('discord.show_name_label')}
					hint={t('discord.show_name_hint')}
					bind:checked={form.show_caller_name}
				/>
				<Checkbox
					label={t('discord.message_label')}
					hint={t('discord.message_hint')}
					bind:checked={form.message}
				/>
				{#if form.message}
					<Checkbox label={t('discord.show_number_label')} bind:checked={form.show_number} />
				{/if}
			</div>
			{#if form.message}
				<Field label={t('discord.ping_role')}>
					{#snippet children(f)}<Select
							{...f}
							options={roleOptions(roles, form.ping_role, t, 'ping', guild)}
							bind:value={form.ping_role}
						/>{/snippet}
				</Field>
			{/if}
			<Field
				label={t('discord.control_role')}
				hint={form.message ? t('discord.control_hint') : t('discord.control_hint_ring')}
			>
				{#snippet children(f)}<Select
						{...f}
						options={roleOptions(roles, form.control_role, t, 'control', guild)}
						bind:value={form.control_role}
					/>{/snippet}
			</Field>
			<h4>{t('discord.section_sounds')}</h4>
			{#each SOUNDS as { sound, field } (sound)}
				<Field
					label={t(`discord.sound_${sound}`)}
					hint={sound === 'ring' ? t('discord.sound_ring_hint') : undefined}
				>
					{#snippet children(f)}<AnnouncementPicker
							{...f}
							department={form.department_id}
							choices={[
								{ value: 'standard', label: t('discord.sound_standard'), sound: soundPath(sound) },
								{ value: 'none', label: t('discord.sound_none') }
							]}
							bind:value={form[field]}
						/>{/snippet}
				</Field>
			{/each}
		</Disclosure>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" icon={ICONS.save} type="submit" form="discord-channel" {busy}
			>{t('discord.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		max-width: 60ch;
	}
	.checks {
		display: grid;
		gap: var(--space-3);
		margin-block-end: var(--space-4);
	}
	h4 {
		margin: var(--space-5) 0 var(--space-3);
		font-size: var(--text-md);
	}
	.departments {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		padding-inline-start: var(--space-5);
	}
</style>
