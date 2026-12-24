<!-- Which side a stereo recording lacks, and from when until when -->
<script lang="ts">
	import type { Recording, RecordingMissingSide } from '#lib/api/recordings.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { partyText } from './recordings.ts';

	let { recording }: { recording: Recording } = $props();

	function text(m: RecordingMissingSide): string {
		const party = partyText(recording[m.side]);
		const from = formatClock(m.from_ms / 1000);
		if (m.to_ms === null)
			return t(m.from_ms ? 'recordings.missing_from' : 'recordings.missing_all', { party, from });
		const to = formatClock(m.to_ms / 1000);
		return t(m.from_ms ? 'recordings.missing_range' : 'recordings.missing_until', { party, from, to });
	}
</script>

{#each recording.missing_sides as m, i (i)}<span>{text(m)}</span>{/each}

<style>
	span {
		display: block;
	}
</style>
