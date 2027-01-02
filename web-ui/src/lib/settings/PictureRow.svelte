<!--
  One picture of Settings › Appearance (the logo, the logo for dark
  backgrounds, the favicon): what shows now, a file picker that uploads
  at once (PUT /api/settings/appearance/files/{kind}), and Remove, which
  asks first. The line under the row says what happened or why not,
  in the server's words when it refused the file.
-->
<script lang="ts">
	import { removePicture, uploadPicture, type Picture, type PictureKind } from '#lib/api/appearance.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import { PICTURE_MAX_BYTES, PICTURE_TYPES, pictureProblem, toBase64 } from './appearance.ts';

	interface Props {
		kind: PictureKind;
		id: string;
		label: string;
		help: string;
		/** What shows without an upload, for the preview */
		fallback: string;
		/** The preview on a dark surface (the logo for dark backgrounds) */
		dark?: boolean;
		picture: Picture | undefined;
		onchange: () => void;
	}

	let { kind, id, label, help, fallback, dark = false, picture, onchange }: Props = $props();

	let busy = $state(false);
	let message = $state('');
	let tone = $state<'ok' | 'error'>('ok');
	let input = $state<HTMLInputElement | null>(null);

	const accept = $derived(PICTURE_TYPES[kind].join(','));
	const limits = $derived(
		t('settings.appearance.picture_limits', {
			types: formatWords(
				PICTURE_TYPES[kind].map((x) => x.replace('image/', '').replace('+xml', '').toUpperCase())
			),
			size: `${formatNumber(PICTURE_MAX_BYTES[kind] / 1024)} KiB`
		})
	);

	async function pick(files: FileList | null) {
		const file = files?.[0];
		if (!file || busy) return;
		message = '';
		const problem = pictureProblem(kind, file);
		if (problem) {
			tone = 'error';
			message = problem === 'type' ? t('settings.appearance.picture_wrong_type') : limits;
			if (input) input.value = '';
			return;
		}
		busy = true;
		try {
			const data = await toBase64(file);
			await withStepUp(() => uploadPicture(kind, file.type, data));
			tone = 'ok';
			message = t('settings.appearance.picture_saved');
			onchange();
		} catch (err) {
			tone = 'error';
			message = failureText(err, t('settings.appearance.picture_failed')) ?? '';
		} finally {
			busy = false;
			if (input) input.value = '';
		}
	}

	async function remove() {
		if (
			busy ||
			!(await confirm({
				title: t('settings.appearance.picture_remove_title'),
				message: t('settings.appearance.picture_remove_message'),
				confirmLabel: t('settings.appearance.picture_remove'),
				confirmIcon: 'delete',
				danger: true
			}))
		)
			return;
		busy = true;
		message = '';
		try {
			await withStepUp(() => removePicture(kind));
			tone = 'ok';
			message = t('settings.appearance.picture_removed');
			onchange();
		} catch (err) {
			tone = 'error';
			message = failureText(err, t('settings.appearance.picture_failed')) ?? '';
		} finally {
			busy = false;
		}
	}
</script>

<SettingRow {id} {label} help={`${help} ${limits}`} keyName={`branding.${kind}`}>
	{#snippet control(f)}
		<div class="picture">
			<span class={['preview', dark && 'on-dark']}>
				<img src={picture?.url || fallback} alt={t('settings.appearance.picture_preview', { name: label })} />
			</span>
			<div class="actions">
				<FilePicker
					id={f.id}
					describedby={f.describedby}
					{accept}
					disabled={busy}
					bind:element={input}
					bind:files={() => null, () => undefined}
					aria-label={t('settings.appearance.picture_upload', { name: label })}
					onchange={(e) => void pick(e.currentTarget.files)}
				/>
				{#if picture}
					<Button variant="danger-quiet" size="sm" icon="delete" disabled={busy} onclick={() => void remove()}
						>{t('settings.appearance.picture_remove_button')}</Button
					>
				{/if}
			</div>
			<FormStatus {message} {tone} />
		</div>
	{/snippet}
</SettingRow>

<style>
	.picture {
		display: grid;
		gap: var(--space-2);
		justify-items: start;
	}
	.preview {
		display: flex;
		align-items: center;
		justify-content: center;
		min-width: 120px;
		max-width: 240px;
		height: 56px;
		padding: var(--space-2) var(--space-3);
		border: 1px solid var(--rule);
		border-radius: var(--radius);
		background: var(--bg);
	}
	/* The logo for dark backgrounds on a dark surface in both themes */
	.preview.on-dark {
		background: var(--text);
	}
	:global(:root[data-theme='dark']) .preview.on-dark {
		background: var(--bg);
	}
	/* and the logo for light backgrounds on a light surface in both */
	:global(:root[data-theme='dark']) .preview:not(.on-dark) {
		background: var(--text);
	}
	.preview img {
		max-width: 100%;
		max-height: 100%;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
</style>
