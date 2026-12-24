/** The ready flows by their id: what each is called and what it does */
export const TEMPLATE_KEY: Readonly<Record<string, { title: string; about: string }>> = {
	closed_hours: { title: 'callflows.template.closed_hours', about: 'callflows.template.closed_hours_about' },
	queue_callback: {
		title: 'callflows.template.queue_callback',
		about: 'callflows.template.queue_callback_about'
	},
	customer_lookup: {
		title: 'callflows.template.customer_lookup',
		about: 'callflows.template.customer_lookup_about'
	},
	holiday: { title: 'callflows.template.holiday', about: 'callflows.template.holiday_about' },
	recording_consent: {
		title: 'callflows.template.recording_consent',
		about: 'callflows.template.recording_consent_about'
	},
	survey_after_call: {
		title: 'callflows.template.survey_after_call',
		about: 'callflows.template.survey_after_call_about'
	},
	menu: { title: 'callflows.template.menu', about: 'callflows.template.menu_about' },
	order_status: { title: 'callflows.template.order_status', about: 'callflows.template.order_status_about' },
	after_hours: { title: 'callflows.template.after_hours', about: 'callflows.template.after_hours_about' }
};
