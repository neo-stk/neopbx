<!--
  Add a live chat widget or change one (chat.edit): its name, department
  and the sites it answers; where chats go, its office hours, the form
  before a chat and when nobody is there; the call button and where calls
  go; how it looks; its own texts per language; and the check and limits
  that keep scripts away. The server checks every value again.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		AGENT_DISPLAYS,
		AGENT_PICTURES,
		ANIMATIONS,
		CHALLENGES,
		FIELD_STATES,
		FONTS,
		POSITIONS,
		STYLES,
		THEMES,
		createWidget,
		removeWidgetIcon,
		setWidgetIcon,
		updateWidget,
		widgetIconUrl,
		type Widget
	} from '#lib/api/livechat.ts';
	import { allSchedules, type Schedule } from '#lib/api/schedules.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import IconField from '#lib/livechat/IconField.svelte';
	import WidgetPreview from '#lib/livechat/WidgetPreview.svelte';
	import type { Sample } from '#lib/livechat/preview.ts';
	import {
		EMPTY_TEXTS,
		FIELD_STATE_KEY,
		LIMIT_BOUNDS,
		LIMIT_KEYS,
		VISITOR_FILES_BOUNDS,
		visitorFilesValue,
		OFFER_CALL_BOUNDS,
		offerCallValue,
		PRECHAT_FIELDS,
		bodyOf,
		changesOf,
		formFromWidget,
		limitValue,
		originLooksRight,
		originsFromText
	} from '#lib/livechat/widgets.ts';
	import { pictureUrl, refreshAvatarDirectory } from '#lib/state/avatars.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ColorField from '#lib/ui/ColorField.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds one */
		widget: Widget | null;
		/** The departments the account may put a widget in; one or none hides the choice */
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (w: Widget) => void;
	}

	let { widget, departments, onclose, onsaved }: Props = $props();

	const adding = untrack(() => widget === null);

	let schedules = $state.raw<Schedule[]>([]);
	$effect(() => {
		const ctrl = new AbortController();
		allSchedules(ctrl.signal).then(
			(s) => (schedules = s),
			() => (schedules = [])
		);
		return () => ctrl.abort();
	});

	const languages = $derived(i18n.available.map((l) => ({ value: l.code, label: l.native })));
	const KEY_OF_LIMIT: Record<(typeof LIMIT_KEYS)[number], string> = {
		sessions_per_hour: 'live_chat.limit_sessions',
		messages_per_minute: 'live_chat.limit_messages',
		calls_per_hour: 'live_chat.limit_calls',
		calls_at_once: 'live_chat.limit_calls_at_once',
		max_call_seconds: 'live_chat.limit_call_seconds',
		waiting_chats: 'live_chat.limit_waiting',
		answer_minutes: 'live_chat.limit_answer_minutes',
		chats_per_day: 'live_chat.limit_chats_day',
		widget_chats_per_day: 'live_chat.limit_widget_chats_day'
	};
	const AGENT_HINT: Record<string, string> = {
		first: 'live_chat.agent_first_hint',
		real: 'live_chat.agent_real_hint',
		default: 'live_chat.agent_default_hint'
	};
	const PICTURE_HINT: Record<string, string> = {
		agreed: 'live_chat.agent_picture_agreed_hint',
		all: 'live_chat.agent_picture_all_hint'
	};
	const PICTURE_KEY: Record<string, string> = {
		agreed: 'live_chat.agent_picture_agreed',
		all: 'live_chat.agent_picture_all',
		off: 'live_chat.agent_picture_off'
	};
	const LOOK_KEY: Record<string, string> = {
		system: 'live_chat.font_system',
		website: 'live_chat.font_website',
		serif: 'live_chat.font_serif',
		ibm_plex_sans: 'live_chat.font_ibm_plex_sans',
		none: 'live_chat.animation_none',
		fade: 'live_chat.animation_fade',
		slide: 'live_chat.animation_slide',
		end: 'live_chat.position_end',
		start: 'live_chat.position_start',
		bubble: 'live_chat.style_bubble',
		bar: 'live_chat.style_bar',
		auto: 'live_chat.theme_auto',
		light: 'live_chat.theme_light',
		dark: 'live_chat.theme_dark',
		first: 'live_chat.agent_first',
		real: 'live_chat.agent_real',
		default: 'live_chat.agent_default',
		proof_of_work: 'live_chat.challenge_proof_of_work',
		off: 'live_chat.challenge_off'
	};
	const PRECHAT_KEY: Record<(typeof PRECHAT_FIELDS)[number], string> = {
		name: 'live_chat.prechat_name',
		email: 'live_chat.prechat_email',
		phone: 'live_chat.prechat_phone'
	};
	const options = (list: readonly string[]) => list.map((v) => ({ value: v, label: t(LOOK_KEY[v] ?? v) }));

	const form = createForm({
		initial: untrack(() => formFromWidget(widget, departments[0]?.id ?? '', i18n.lang)),
		validate: (v) => {
			const origins = originsFromText(v.origins);
			const badOrigin = origins.find((o) => !originLooksRight(o));
			const badLimit = LIMIT_KEYS.find((k) => limitValue(k, v.limits[k]) === null);
			return {
				name: v.name.trim() ? undefined : t('live_chat.name_required'),
				origins: badOrigin
					? t('live_chat.origin_bad', { origin: badOrigin })
					: origins.length > 20
						? t('api_errors.widget_origin_invalid')
						: undefined,
				call_destination:
					v.call_enabled && !v.call_destination ? t('live_chat.call_destination_required') : undefined,
				offer_call:
					v.call_enabled && offerCallValue(v.offer_call) === null
						? t('live_chat.limit_bad', {
								what: t('live_chat.field_offer_call'),
								min: OFFER_CALL_BOUNDS[0],
								max: OFFER_CALL_BOUNDS[1]
							})
						: undefined,
				offline_mail_to:
					v.offline_mail_to.trim() && !/^[^\s@<>"]+@[^\s@<>"]+\.[^\s@<>"]+$/.test(v.offline_mail_to.trim())
						? t('api_errors.widget_mail_invalid')
						: undefined,
				look:
					v.look.agent_display === 'default' && !v.look.agent_name.trim()
						? t('live_chat.agent_name_required')
						: undefined,
				limits: badLimit
					? t('live_chat.limit_bad', {
							what: t(KEY_OF_LIMIT[badLimit]),
							min: LIMIT_BOUNDS[badLimit][0],
							max: LIMIT_BOUNDS[badLimit][1]
						})
					: undefined,
				visitor_files:
					visitorFilesValue(v.visitor_files) === null
						? t('live_chat.limit_bad', {
								what: t('live_chat.field_visitor_files'),
								min: VISITOR_FILES_BOUNDS[0],
								max: VISITOR_FILES_BOUNDS[1]
							})
						: undefined
			};
		},
		submit: async (v) => {
			const body = bodyOf(v);
			if (departments.length <= 1) delete body.department_id;
			// Kept at once: when only the icon is refused, the next Save changes the widget made here
			let saved = (kept = kept ? await updateWidget(kept.id, changesOf(kept, v)) : await createWidget(body));
			if (icon instanceof File) saved = kept = await setWidgetIcon(saved.id, icon);
			else if (icon === null && saved.icon_version) saved = kept = await removeWidgetIcon(saved.id);
			toast.success(t(adding ? 'live_chat.added_done' : 'live_chat.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});

	// The icon: a file to save, null to go back to the speech bubble, undefined for the widget's own
	let icon = $state.raw<File | null | undefined>(undefined);
	let kept: Widget | null = untrack(() => widget);
	let chosenUrl = $state('');
	$effect(() => {
		if (!(icon instanceof File)) return;
		const url = URL.createObjectURL(icon);
		chosenUrl = url;
		return () => {
			chosenUrl = '';
			URL.revokeObjectURL(url);
		};
	});
	const iconUrl = $derived(
		icon instanceof File
			? chosenUrl
			: icon === undefined && widget?.icon_version
				? widgetIconUrl(widget.id, widget.icon_version)
				: ''
	);

	// The preview's agent is the reader, with their picture
	$effect(() => refreshAvatarDirectory());
	const sample = $derived.by<Sample>(() => {
		const v = form.values;
		const me = session.user;
		const name = me?.display_name ?? '';
		const showsPicture = v.look.agent_display !== 'default' && v.look.agent_picture !== 'off';
		// The widget's own language, else the one whose texts are being written
		const language = v.language || v.texts_language;
		return {
			look: v.look,
			language,
			texts: v.texts[language] ?? EMPTY_TEXTS,
			icon: iconUrl,
			calls: v.call_enabled,
			question: t('live_chat.preview_question'),
			answer: t('live_chat.preview_answer'),
			agent:
				v.look.agent_display === 'default'
					? v.look.agent_name
					: v.look.agent_display === 'first'
						? (name.split(' ')[0] ?? '')
						: name,
			picture: showsPicture && me?.avatar_version ? pictureUrl({ id: me.id }) : ''
		};
	});

	/* The texts of the language the sheet edits */
	const textsOf = (lang: string) => {
		if (!form.values.texts[lang]) form.values.texts[lang] = { ...EMPTY_TEXTS };
		return form.values.texts[lang];
	};
	$effect(() => {
		const lang = form.values.texts_language;
		untrack(() => textsOf(lang));
	});
</script>

<Sheet
	class="widget-sheet"
	wide
	title={adding ? t('live_chat.add_title') : t('live_chat.edit_title', { name: widget?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('live_chat.field_name')}
			hint={t('live_chat.field_name_hint')}
			error={form.errors.name}
			required
		>
			{#snippet children(f)}<Input
					{...f}
					class="w-name"
					data-autofocus
					maxlength={80}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if departments.length > 1}
			<Field label={t('live_chat.field_department')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="w-department"
						options={departments.map((d) => ({ value: d.id, label: d.name }))}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<Switch
			class="w-enabled"
			label={t('live_chat.field_enabled')}
			hint={t('live_chat.field_enabled_hint')}
			bind:checked={form.values.enabled}
		/>
		<Field
			label={t('live_chat.field_sites')}
			hint={t('live_chat.field_sites_hint')}
			error={form.errors.origins}
		>
			{#snippet children(f)}<Textarea
					{...f}
					class="w-sites"
					rows={3}
					bind:value={form.values.origins}
				/>{/snippet}
		</Field>
		<Field label={t('live_chat.field_language')} hint={t('live_chat.field_language_hint')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					class="w-language"
					options={[{ value: '', label: t('live_chat.language_browser') }, ...languages]}
					bind:value={form.values.language}
				/>{/snippet}
		</Field>

		<FormSection title={t('live_chat.section_chat')}>
			<Field label={t('live_chat.field_destination')} hint={t('live_chat.field_destination_hint')}>
				{#snippet children(f)}<DestinationPicker
						{...f}
						none={t('live_chat.destination_none')}
						department={departments.length > 1 ? form.values.department_id : undefined}
						bind:value={form.values.destination}
					/>{/snippet}
			</Field>
			<Field label={t('live_chat.field_hours')} hint={t('live_chat.field_hours_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="w-hours"
						options={[
							{ value: '', label: t('live_chat.hours_always') },
							...schedules.map((s) => ({ value: s.id, label: s.name }))
						]}
						bind:value={form.values.schedule_id}
					/>{/snippet}
			</Field>
			{#each PRECHAT_FIELDS as name (name)}
				<Field label={t(PRECHAT_KEY[name])} width="short">
					{#snippet children(f)}<Select
							{...f}
							class="w-prechat-{name}"
							options={FIELD_STATES.map((s) => ({ value: s, label: t(FIELD_STATE_KEY[s]) }))}
							bind:value={form.values.prechat[name]}
						/>{/snippet}
				</Field>
			{/each}
			<Switch
				class="w-offline"
				label={t('live_chat.field_offline_form')}
				hint={t('live_chat.field_offline_form_hint')}
				bind:checked={form.values.offline_form}
			/>
			{#if form.values.offline_form}
				<Field
					label={t('live_chat.field_offline_mail')}
					hint={t('live_chat.field_offline_mail_hint')}
					error={form.errors.offline_mail_to}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="w-offline-mail"
							type="email"
							bind:value={form.values.offline_mail_to}
						/>{/snippet}
				</Field>
			{/if}
			<Switch
				class="w-ratings"
				label={t('live_chat.field_ratings')}
				bind:checked={form.values.ratings_enabled}
			/>
			<Switch
				class="w-transcript"
				label={t('live_chat.field_transcript')}
				hint={t('live_chat.field_transcript_hint')}
				bind:checked={form.values.transcript_enabled}
			/>
		</FormSection>

		<FormSection title={t('live_chat.section_calls')}>
			<Switch
				class="w-calls"
				label={t('live_chat.field_calls')}
				hint={t('live_chat.field_calls_hint')}
				bind:checked={form.values.call_enabled}
			/>
			{#if form.values.call_enabled}
				<Field label={t('live_chat.field_call_destination')} error={form.errors.call_destination} required>
					{#snippet children(f)}<DestinationPicker
							{...f}
							department={departments.length > 1 ? form.values.department_id : undefined}
							bind:value={form.values.call_destination}
						/>{/snippet}
				</Field>
				<Field
					label={t('live_chat.field_offer_call')}
					hint={t('live_chat.field_offer_call_hint')}
					error={form.errors.offer_call}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							class="w-offer-call"
							inputmode="numeric"
							bind:value={form.values.offer_call}
						/>{/snippet}
				</Field>
			{/if}
		</FormSection>

		<FormSection title={t('live_chat.section_look')}>
			<div class="look">
				<div class="look-fields">
					<Field label={t('live_chat.field_color')} width="medium">
						{#snippet children(f)}<ColorField
								{...f}
								label={t('live_chat.field_color')}
								bind:value={form.values.look.color}
							/>{/snippet}
					</Field>
					<Field
						label={t('live_chat.field_position')}
						hint={t('live_chat.field_position_hint')}
						width="medium"
					>
						{#snippet children(f)}<Select
								{...f}
								class="w-position"
								options={options(POSITIONS)}
								bind:value={form.values.look.position}
							/>{/snippet}
					</Field>
					<Field label={t('live_chat.field_style')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								class="w-style"
								options={options(STYLES)}
								bind:value={form.values.look.style}
							/>{/snippet}
					</Field>
					<IconField own={!!iconUrl} onchoose={(f) => (icon = f)} onremove={() => (icon = null)} />
					<Field
						label={t('live_chat.field_font')}
						hint={form.values.look.font === 'website' ? t('live_chat.font_website_hint') : ''}
						width="medium"
					>
						{#snippet children(f)}<Select
								{...f}
								class="w-font"
								options={options(FONTS)}
								bind:value={form.values.look.font}
							/>{/snippet}
					</Field>
					<Field label={t('live_chat.field_animation')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								class="w-animation"
								options={options(ANIMATIONS)}
								bind:value={form.values.look.animation}
							/>{/snippet}
					</Field>
					<Field label={t('live_chat.field_theme')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								class="w-theme"
								options={options(THEMES)}
								bind:value={form.values.look.theme}
							/>{/snippet}
					</Field>
					<Switch
						class="w-mobile"
						label={t('live_chat.field_mobile')}
						bind:checked={form.values.look.show_on_mobile}
					/>
					<Field
						label={t('live_chat.field_agent')}
						hint={t(AGENT_HINT[form.values.look.agent_display] ?? '')}
						error={form.errors.look}
						width="medium"
					>
						{#snippet children(f)}<Select
								{...f}
								class="w-agent"
								options={options(AGENT_DISPLAYS)}
								bind:value={form.values.look.agent_display}
							/>{/snippet}
					</Field>
					{#if form.values.look.agent_display === 'default'}
						<Field label={t('live_chat.field_agent_name')} width="medium" required>
							{#snippet children(f)}<Input
									{...f}
									class="w-agent-name"
									maxlength={80}
									bind:value={form.values.look.agent_name}
								/>{/snippet}
						</Field>
					{:else}
						<Field
							label={t('live_chat.field_agent_picture')}
							hint={t(PICTURE_HINT[form.values.look.agent_picture] ?? '')}
							width="medium"
						>
							{#snippet children(f)}<Select
									{...f}
									class="w-agent-picture"
									options={AGENT_PICTURES.map((p) => ({ value: p, label: t(PICTURE_KEY[p] ?? p) }))}
									bind:value={form.values.look.agent_picture}
								/>{/snippet}
						</Field>
					{/if}
				</div>
				<WidgetPreview {sample} />
			</div>
		</FormSection>

		<FormSection title={t('live_chat.section_texts')}>
			<Field
				label={t('live_chat.field_texts_language')}
				hint={t('live_chat.field_texts_hint')}
				width="medium"
			>
				{#snippet children(f)}<Select
						{...f}
						class="w-texts-language"
						options={languages}
						bind:value={form.values.texts_language}
					/>{/snippet}
			</Field>
			{@const texts = form.values.texts[form.values.texts_language]}
			{#if texts}
				<Field label={t('live_chat.field_title')}>
					{#snippet children(f)}<Input
							{...f}
							class="w-title"
							maxlength={80}
							bind:value={texts.title}
						/>{/snippet}
				</Field>
				<Field label={t('live_chat.field_greeting_online')}>
					{#snippet children(f)}<Textarea
							{...f}
							class="w-greeting"
							rows={2}
							maxlength={500}
							bind:value={texts.greeting_online}
						/>{/snippet}
				</Field>
				<Field label={t('live_chat.field_greeting_offline')}>
					{#snippet children(f)}<Textarea
							{...f}
							rows={2}
							maxlength={500}
							bind:value={texts.greeting_offline}
						/>{/snippet}
				</Field>
				<Field label={t('live_chat.field_privacy')} hint={t('live_chat.field_privacy_hint')}>
					{#snippet children(f)}<Textarea
							{...f}
							rows={2}
							maxlength={500}
							bind:value={texts.privacy_notice}
						/>{/snippet}
				</Field>
			{/if}
		</FormSection>

		<FormSection title={t('live_chat.section_protection')}>
			<Field label={t('live_chat.field_challenge')} hint={t('live_chat.field_challenge_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="w-challenge"
						options={options(CHALLENGES)}
						bind:value={form.values.challenge}
					/>{/snippet}
			</Field>
			{#each LIMIT_KEYS as key (key)}
				<Field
					label={t(KEY_OF_LIMIT[key])}
					hint={t('live_chat.limit_range', { min: LIMIT_BOUNDS[key][0], max: LIMIT_BOUNDS[key][1] })}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							class="w-limit-{key}"
							inputmode="numeric"
							bind:value={form.values.limits[key]}
						/>{/snippet}
				</Field>
			{/each}
			{#if form.errors.limits}<p class="limits-error" role="alert">{form.errors.limits}</p>{/if}
			<Field
				label={t('live_chat.field_visitor_files')}
				hint={t('live_chat.field_visitor_files_hint')}
				error={form.errors.visitor_files}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						class="w-visitor-files"
						inputmode="numeric"
						bind:value={form.values.visitor_files}
					/>{/snippet}
			</Field>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('live_chat.add') : t('live_chat.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.look {
		display: grid;
		gap: var(--space-4) var(--space-5);
	}
	.look-fields {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.look-fields > :global(.form-group) {
		margin: 0;
	}
	.look > :global(.preview) {
		order: -1;
	}
	@media (min-width: 720px) {
		.look > :global(.preview) {
			order: 0;
		}
		.look {
			grid-template-columns: minmax(0, 1fr) auto;
			align-items: start;
		}
		.look > :global(.preview) {
			position: sticky;
			top: var(--space-4);
		}
	}
	.limits-error {
		margin: 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
</style>
