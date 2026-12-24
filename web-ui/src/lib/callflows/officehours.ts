import type { FlowDocument } from '#lib/api/callflows.ts';

/** Office hours as the call flow pages list them. */
export interface HoursChoice {
	id: string;
	department_id: string;
	department_hours: boolean;
}

/**
 * The office hours a call flow's office hours step checks when nobody chose
 * any: the department's main hours, else its only ones, else none (''). Never
 * another department's (#1014).
 */
export function departmentHours(list: readonly HoursChoice[], departmentId: string): string {
	const own = list.filter((s) => s.department_id === departmentId);
	return (own.find((s) => s.department_hours) ?? (own.length === 1 ? own[0] : undefined))?.id ?? '';
}

/** A ready flow with the office hours put in where a step names none; the step says to choose them without any */
export function withHours(doc: FlowDocument, scheduleId: string): FlowDocument {
	if (!scheduleId) return doc;
	return {
		...doc,
		nodes: doc.nodes.map((n) =>
			n.type === 'office_hours' && !n.config.schedule_id
				? { ...n, config: { ...n.config, schedule_id: scheduleId } }
				: n
		)
	};
}
