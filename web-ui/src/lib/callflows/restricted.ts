/**
 * Steps that need a permission besides changing flows, since they send
 * something out: an SMS step (texts), and a mail step that attaches a
 * recording. The server refuses them (docs/call-flows.md); the designer
 * says so before the save.
 */
import type { FlowDocument, FlowNode } from '#lib/api/callflows.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { typeName } from './labels.ts';

/** The department where the person lacks each permission; left out where they have it */
export interface Restricted {
	texts?: string | undefined;
	recordings?: string | undefined;
}

type Kind = keyof Restricted;

/** Which permission a step needs, none for most */
export function kindOf(node: FlowNode): Kind | undefined {
	if (node?.type === 'send_sms') return 'texts';
	if (node?.type === 'email' && node.config?.recording) return 'recordings';
	return undefined;
}

const SETTINGS: Readonly<Record<Kind, readonly string[]>> = {
	texts: ['to', 'text'],
	recordings: ['to', 'subject', 'body', 'recording']
};

/** The department that keeps the person from adding or changing the step, '' for none */
export function restrictedIn(r: Restricted, node: FlowNode): string {
	const kind = kindOf(node);
	return (kind && r[kind]) || '';
}

/** The first step of next that the person may not save over saved */
export function refusedChange(r: Restricted, saved: FlowDocument, next: FlowDocument): FlowNode | undefined {
	return next.nodes.find((node) => {
		if (!restrictedIn(r, node)) return false;
		const kind = kindOf(node) as Kind;
		const before = saved.nodes.find((old) => old.type === node.type && old.id === node.id);
		return !before || SETTINGS[kind].some((name) => before.config[name] !== node.config[name]);
	});
}

/** Why the person may not change the step, or with publishing not publish it; '' when they may */
export function refusal(r: Restricted, node: FlowNode | undefined, publishing = false): string {
	const kind = node && kindOf(node);
	const department = (kind && r[kind]) || '';
	if (!node || !kind || !department) return '';
	if (!publishing)
		return kind === 'texts'
			? t('callflows.sms_permission', { department })
			: t('callflows.recording_permission', { department });
	const step = node.label?.trim() || node.id || typeName(node.type);
	return kind === 'texts'
		? t('api_errors.call_flow_sms_publish_permission', { step, department })
		: t('api_errors.call_flow_recording_mail_publish_permission', { step, department });
}

/** Why the person may not add a step of the type, '' when they may */
export const typeReason = (r: Restricted, type: string): string =>
	type === 'send_sms' && r.texts ? t('callflows.sms_permission', { department: r.texts }) : '';

/** Whether a mail step offers the attachment: once the flow records something, or while one is set */
export const offersAttachment = (doc: FlowDocument, node: FlowNode): boolean =>
	!!node.config.recording || messageVariables(doc).length > 0;

/** What the open step says: also a mail without a recording, which the person may not attach */
export const stepReason = (r: Restricted, doc: FlowDocument, node: FlowNode): string =>
	node.type === 'email' && r.recordings && offersAttachment(doc, node)
		? t('callflows.recording_permission', { department: r.recordings })
		: refusal(r, node);

/** What a check of a document or a move says the person lacks; '' for nothing */
export function missing(result: {
	sms_permission_required_in?: string | undefined;
	recording_permission_required_in?: string | undefined;
}): string {
	if (result.sms_permission_required_in)
		return t('callflows.sms_permission', { department: result.sms_permission_required_in });
	if (result.recording_permission_required_in)
		return t('callflows.recording_permission', { department: result.recording_permission_required_in });
	return '';
}

/** Whether a setting is the message a mail attaches, which only a record step's variable gives */
export const isAttachment = (node: FlowNode, field: string) => node.type === 'email' && field === 'recording';

/** The variables the document's record steps keep a message in */
export function messageVariables(doc: FlowDocument): string[] {
	return [
		...new Set(doc.nodes.filter((n) => n.type === 'record').map((n) => String(n.config.variable ?? '')))
	].filter(Boolean);
}

/** A ready flow for someone who may not send recordings out: its mails go without the file */
export const withoutAttachments = (doc: FlowDocument): FlowDocument => ({
	...doc,
	nodes: doc.nodes.map((n) =>
		kindOf(n) === 'recordings' ? { ...n, config: { ...n.config, recording: '' } } : n
	)
});
