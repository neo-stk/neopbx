// @vitest-environment node
/**
 * The valibot schemas the console reads answers with (src/lib/api) take
 * exactly what neopbx-server/openapi/openapi.json describes: the same
 * member names, a member optional only where openapi.json does not
 * require it, nullable only where openapi.json allows null, at every depth.
 * v.object drops members it does not name, so a schema that lost a member
 * or grew one the server never sends would otherwise read every answer
 * without a word (#148). Every exported schema of src/lib/api and of the
 * shell (src/lib/shell/api.ts) is compared here or has a reason in
 * NOT_COMPARED, so a new schema cannot stay out unseen (#168, #172).
 */
import * as v from 'valibot';
import { describe, expect, test } from 'vitest';
import { AccountSettings } from '../../src/lib/api/accountSettings.ts';
import {
	CallMove,
	MyCallerIDs,
	OwnCall,
	OwnCallPage,
	ShownCallerID,
	OwnDevice,
	OwnDevicePage
} from '../../src/lib/api/owndevices.ts';
import { AuditEntry, AuditPage } from '../../src/lib/api/audit.ts';
import {
	Call,
	CallFilters,
	CallLeg,
	CallPage,
	CallTraceStep,
	CallTraceStepPage,
	CallSegment,
	LiveCall,
	LiveCallPage,
	Overview
} from '../../src/lib/api/calls.ts';
import {
	ChatContact,
	ChatContactPage,
	ChatConversation,
	ChatConversationClosed,
	ChatConversationPage,
	ChatFile,
	ChatMember,
	ChatMemberPage,
	ChatMessage,
	ChatMessagePage,
	ChatPersonResult,
	ChatPersonResultPage,
	ChatPreferences,
	ChatQuickReply,
	ChatQuickReplyPage,
	ChatSearchResult,
	ChatSearchResultPage,
	ChatSettings,
	ChatSMSNumber,
	ChatSMSNumberPage,
	ChatSMSSettings,
	ChatUnread
} from '../../src/lib/api/chat.ts';
import {
	CallListEntry,
	Callee,
	ConferenceLive,
	ConferenceSettings,
	LiveRecording,
	ConferenceRoom,
	ConferenceRoomPage,
	Participant
} from '../../src/lib/api/conferences.ts';
import { Bootstrap, NavArea, NavEntry, NavTab, PanelAccess } from '../../src/lib/api/console.ts';
import {
	Department,
	DepartmentPage,
	Member,
	MemberPage,
	MemberRemoved,
	MemberSet
} from '../../src/lib/api/departments.ts';
import {
	Device,
	DevicePage,
	DeviceRegistrations,
	DeviceSecret,
	Extension,
	ExtensionBulkCheck,
	ExtensionList,
	ExtensionPage,
	FreeNumbers,
	NumberEntry,
	NumberPage,
	NumberSpace
} from '../../src/lib/api/extensions.ts';
import {
	Fax,
	FaxBox,
	FaxBoxPage,
	FaxDetection,
	FaxDetectionPage,
	FaxLimits,
	FaxPage,
	FaxSettings
} from '../../src/lib/api/fax.ts';
import {
	Block,
	BlockedWaiting,
	BusyWidget,
	BusyWidgetPage,
	Embed,
	Limits,
	Look,
	Prechat,
	Texts,
	Visitor,
	VisitorPage,
	Widget,
	WidgetPage
} from '../../src/lib/api/livechat.ts';
import { Door, DoorPage } from '../../src/lib/api/doors.ts';
import { HotDeskDevice, HotDeskDevicePage, HotDeskSettings, HotDeskUser } from '../../src/lib/api/hotdesk.ts';
import { ImpersonationStatus } from '../../src/lib/api/impersonation.ts';
import {
	Connection as MeetingConnection,
	Joined as MeetingJoined,
	Me as MeetingMe,
	Meeting,
	MeetingPage,
	Message as MeetingMessage,
	Participant as MeetingParticipant,
	Public as MeetingPublic,
	Recording as MeetingRecording,
	Settings as MeetingSettings,
	State as MeetingState,
	Status as MeetingStatus
} from '../../src/lib/api/meetings.ts';
import { Me, PasswordChanged, RecoveryCodes, StepUp, TotpStart } from '../../src/lib/api/me.ts';
import {
	ExtensionChoice,
	GroupMember,
	IntercomSettings,
	PagingGroup,
	PagingGroupPage,
	RingGroup,
	RingGroupPage
} from '../../src/lib/api/ringgroups.ts';
import {
	ParkedCall,
	ParkedParty,
	ParkingSettings,
	ParkSlot,
	ParkSlotPage
} from '../../src/lib/api/parking.ts';
import {
	CallRecordingState,
	Recording,
	RecordingCut,
	RecordingPage,
	RecordingParty,
	RecordingMissingSide,
	RecordingPause,
	RecordingRule,
	RecordingRulePage,
	RecordingSettings,
	RecordingStorage
} from '../../src/lib/api/recordings.ts';
import { CatalogSection, PermissionCatalog, Role, RolePage } from '../../src/lib/api/roles.ts';
import {
	SpeechHit,
	SpeechHitPage,
	SpeechInstall,
	SpeechJobDone,
	SpeechLocalSettings,
	SpeechLocalStatus,
	SpeechModel,
	SpeechQueueItem,
	SpeechResult,
	SpeechSegment,
	SpeechServiceSettings,
	SpeechSettings,
	SpeechStatus
} from '../../src/lib/api/speech.ts';
import {
	Box as VoicemailBox,
	BoxPage as VoicemailBoxPage,
	Greeting as VoicemailGreeting,
	GreetingPage as VoicemailGreetingPage,
	Message as VoicemailMessage,
	MessagePage as VoicemailMessagePage,
	MyBox as VoicemailMyBox,
	MyBoxPage as VoicemailMyBoxPage,
	Settings as VoicemailSettings,
	Usage as VoicemailUsage
} from '../../src/lib/api/voicemail.ts';
import {
	AuthState,
	Languages,
	LinkInfo,
	LoginResult,
	TotpStart as SignInTotpStart
} from '../../src/lib/api/signin.ts';
import {
	DiscoveredPhone,
	DiscoveredPhonePage,
	Phone,
	PhoneConfig,
	PhoneFetch,
	PhoneFetchPage,
	PhoneModel,
	PhonePage,
	PhoneProvisioning,
	PhoneVendor,
	ProvisioningSettings
} from '../../src/lib/api/phones.ts';
import { IVRGreeting, IVRLanguageRule, IVRMenu, IVRMenuPage, IVROption } from '../../src/lib/api/ivr.ts';
import {
	CallFlow,
	CallFlowDetail,
	CallFlowPage,
	Catalogue,
	Component as CallFlowComponent,
	Edge as CallFlowEdge,
	Finding as CallFlowFinding,
	FlowDocument,
	Limits as CallFlowLimits,
	Run as CallFlowRun,
	Settings as CallFlowSettings,
	Template as CallFlowTemplate,
	TraceEvent as CallFlowTraceEvent,
	Variable as CallFlowVariable,
	Version as CallFlowVersion,
	VersionDetail as CallFlowVersionDetail,
	VersionPage as CallFlowVersionPage
} from '../../src/lib/api/callflows.ts';
import {
	DID,
	DIDPage,
	HolidayDate,
	HolidayDatePage,
	HolidaySet,
	HolidaySetPage,
	HolidaySetYear,
	InboundRule,
	InboundRulePage,
	Schedule,
	ScheduleHoliday,
	ScheduleOpenDay,
	ScheduleOverride,
	SchedulePage,
	ScheduleRange,
	ScheduleState,
	ScheduleUse
} from '../../src/lib/api/schedules.ts';
import {
	AlertSettings,
	AlertTopic,
	AvailableRelease,
	MailPreview,
	MailTemplate,
	MailTemplateItem,
	MailTemplateItemPage,
	MailTemplateText,
	Parameter,
	OSRestart,
	OSRestartHold,
	OSSettings,
	OSStatusView,
	OSView,
	ParameterPage,
	SSHKey,
	SSHStatus,
	Standby,
	StandbyState,
	ServerClock,
	StorageArea,
	StorageDisk,
	StorageReport,
	StorageThresholds,
	UpdateResult,
	UpdateSettings,
	UpdateStatus
} from '../../src/lib/api/system.ts';
import {
	MyAgent,
	MyQueue,
	MyQueuePage,
	Queue,
	QueueAgent,
	QueueAgentCounts,
	QueueCaller,
	QueueChats,
	QueueCounters,
	QueueListItem,
	QueueLive,
	QueueLiveAgent,
	QueueLiveSummary,
	QueuePage
} from '../../src/lib/api/queues.ts';
import { Token, TokenCreated, TokenPage } from '../../src/lib/api/tokens.ts';
import {
	PushSubscription,
	PushSubscriptionPage,
	WebCallerCredentials,
	WebCallerProfile,
	WebCallerPush,
	WebCallerSettings
} from '../../src/lib/api/webcaller.ts';
import {
	LookupContact,
	LookupContactPage,
	LookupMapping,
	LookupProvider,
	LookupProviderPage,
	LookupRequest,
	LookupTemplate,
	LookupTemplatePage,
	LookupTest
} from '../../src/lib/api/lookup.ts';
import {
	PhonebookEntry,
	PhonebookEntryPage,
	PhonebookImport,
	PhonebookSettings,
	PhonebookLookup
} from '../../src/lib/api/phonebook.ts';
import {
	CallLimitsAnswer,
	Country,
	PasswordPolicy,
	SecurityCheck,
	SecurityEntry,
	SecurityEntryPage,
	SecurityEventPage,
	SecurityFeedAnswer,
	SecurityFeedPage,
	SecuritySettings,
	SecurityStatus,
	WeakPasswordPage
} from '../../src/lib/api/security.ts';
import {
	Ended,
	Membership,
	PanelAccessRows,
	PasswordLink,
	Session,
	SessionPage,
	User,
	UserCreated,
	UserPage
} from '../../src/lib/api/users.ts';
import {
	BlockedNumber,
	CallingSettings,
	CountryPlan,
	DepartmentEmergency,
	DryRun,
	DryRunTrunk,
	Emergency,
	OutboundRule,
	RefusedRange
} from '../../src/lib/api/callrules.ts';
import {
	DestinationOption,
	Provider,
	ProviderField,
	ProviderProfile,
	ProviderVariant,
	Trunk,
	TrunkDepartment,
	TrunkStatus
} from '../../src/lib/api/trunks.ts';
import {
	Site,
	SiteCode,
	SiteDevice,
	SiteDevicePage,
	SiteDiscovered,
	SiteDiscoveredPage,
	SitePage,
	SiteEmergencyLine,
	SiteLineStatus,
	SiteLineTest,
	SitePhone,
	SitePhonePage,
	SiteRefusal,
	SiteSettings,
	SiteStatus
} from '../../src/lib/api/sites.ts';
import {
	KioskLink,
	MonitorAgent,
	MonitorCaller,
	MonitorParty,
	MonitorQueue,
	MonitorQueueItem,
	MonitorQueuePage,
	MonitorSession,
	MonitorSessionPage,
	MonitorSettings,
	MonitorStarted,
	QueueSupervisor,
	QueueSupervisorPage,
	Switchboard,
	SwitchboardAgent,
	SwitchboardCall,
	SwitchboardExtension,
	SwitchboardParty,
	SwitchboardWaiting,
	Wallboard,
	WallboardBoard,
	WallboardNumbers,
	WallboardPage
} from '../../src/lib/api/supervisor.ts';
import { component, described, flatObject, resolved, type Schema } from './helpers/openapi.ts';

type Valibot = {
	type: string;
	wrapped?: Valibot;
	entries?: Record<string, Valibot>;
	item?: Valibot;
	pipe?: Valibot[];
};

/** A valibot schema without its wrappers: what it is, and whether it takes undefined or null */
function unwrap(s: Valibot): { schema: Valibot; optional: boolean; nullable: boolean } {
	let schema = s;
	let optional = false;
	let nullable = false;
	for (;;) {
		if (schema.type === 'optional' || schema.type === 'exact_optional') optional = true;
		else if (schema.type === 'nullable') nullable = true;
		else if (schema.type === 'nullish') optional = nullable = true;
		else if (schema.pipe && schema.pipe[0] !== schema) {
			schema = schema.pipe[0]!;
			continue;
		} else return { schema, optional, nullable };
		schema = schema.wrapped!;
	}
}

/** Whether an openapi.json schema takes null, and the schema of its other values */
function openNullable(schema: Schema): { schema: Schema; nullable: boolean } {
	const s = resolved(schema);
	const types = Array.isArray(s.type) ? (s.type as string[]) : s.type ? [s.type as string] : [];
	if (types.includes('null')) return { schema: s, nullable: true };
	if (Array.isArray(s.enum) && s.enum.includes(null)) return { schema: s, nullable: true };
	// A nullable member is oneOf or anyOf with a null part
	for (const key of ['oneOf', 'anyOf'] as const) {
		const parts = s[key];
		if (!Array.isArray(parts)) continue;
		const rest = (parts as Schema[]).filter((x) => resolved(x).type !== 'null');
		if (rest.length < parts.length)
			return { schema: rest.length === 1 ? resolved(rest[0]!) : { [key]: rest }, nullable: true };
	}
	return { schema: s, nullable: false };
}

/**
 * How a valibot schema and an openapi.json schema part ways, by path. part:
 * the console reads only some of the members, so the ones it leaves out are
 * fine.
 */
function drift(valibot: Valibot, schema: Schema, at = '$', part = false): string[] {
	const out: string[] = [];
	const { schema: vs } = unwrap(valibot);
	const open = openNullable(schema).schema;
	if (vs.type === 'object' || vs.type === 'loose_object' || vs.type === 'strict_object') {
		const { properties, required } = flatObject(open);
		// An object both sides leave open (a record of settings, a palette)
		if (Object.keys(properties).length === 0 && Object.keys(vs.entries ?? {}).length === 0) return out;
		const names = new Set([...Object.keys(vs.entries ?? {}), ...Object.keys(properties)]);
		for (const name of [...names].sort()) {
			const here = `${at}.${name}`;
			const entry = vs.entries?.[name];
			const prop = properties[name] as Schema | undefined;
			if (!entry) {
				if (!part) out.push(`${here}: openapi.json has it, the console schema does not`);
				continue;
			}
			if (!prop) {
				out.push(`${here}: the console schema has it, openapi.json does not`);
				continue;
			}
			const e = unwrap(entry);
			const isRequired = required.includes(name);
			if (e.optional === isRequired)
				out.push(
					`${here}: ${isRequired ? 'required in openapi.json, optional in the console schema' : 'optional in openapi.json, required in the console schema'}`
				);
			const p = openNullable(prop);
			if (e.nullable !== p.nullable)
				out.push(
					`${here}: ${p.nullable ? 'openapi.json allows null, the console schema does not' : 'the console schema allows null, openapi.json does not'}`
				);
			out.push(...drift(entry, prop, here, part));
		}
		return out;
	}
	if (vs.type === 'array' && vs.item) {
		const items = open.items as Schema | undefined;
		if (items) out.push(...drift(vs.item, items, `${at}[]`, part));
	}
	if (vs.type === 'picklist' && Array.isArray(open.enum)) {
		const known = new Set((vs as unknown as { options: string[] }).options);
		const said = new Set((open.enum as (string | null)[]).filter((x) => x !== null));
		for (const x of said)
			if (!known.has(x)) out.push(`${at}: the console schema does not take ${JSON.stringify(x)}`);
		for (const x of known)
			if (!said.has(x)) out.push(`${at}: openapi.json does not name ${JSON.stringify(x)}`);
	}
	return out;
}

/** Each console schema and the openapi.json schema it reads */
const PAIRS: [string, unknown, string][] = [
	['ChatContact', ChatContact, 'ChatContact'],
	['ChatContactPage', ChatContactPage, 'ChatContactPage'],
	['ChatConversation', ChatConversation, 'ChatConversation'],
	['ChatConversationClosed', ChatConversationClosed, 'ChatConversationClosed'],
	['ChatConversationPage', ChatConversationPage, 'ChatConversationPage'],
	['ChatFile', ChatFile, 'ChatFile'],
	['ChatMember', ChatMember, 'ChatMember'],
	['ChatMemberPage', ChatMemberPage, 'ChatMemberPage'],
	['ChatMessage', ChatMessage, 'ChatMessage'],
	['ChatMessagePage', ChatMessagePage, 'ChatMessagePage'],
	['ChatPersonResult', ChatPersonResult, 'ChatPersonResult'],
	['ChatPersonResultPage', ChatPersonResultPage, 'ChatPersonResultPage'],
	['ChatPreferences', ChatPreferences, 'ChatPreferences'],
	['ChatQuickReply', ChatQuickReply, 'ChatQuickReply'],
	['ChatQuickReplyPage', ChatQuickReplyPage, 'ChatQuickReplyPage'],
	['ChatSearchResult', ChatSearchResult, 'ChatSearchResult'],
	['ChatSearchResultPage', ChatSearchResultPage, 'ChatSearchResultPage'],
	['ChatSettings', ChatSettings, 'ChatSettings'],
	['ChatSMSNumber', ChatSMSNumber, 'ChatSMSNumber'],
	['ChatSMSNumberPage', ChatSMSNumberPage, 'ChatSMSNumberPage'],
	['ChatSMSSettings', ChatSMSSettings, 'ChatSMSSettings'],
	['ChatUnread', ChatUnread, 'ChatUnread'],
	['Meeting', Meeting, 'Meeting'],
	['MeetingPage', MeetingPage, 'MeetingPage'],
	['MeetingParticipant', MeetingParticipant, 'MeetingParticipant'],
	['MeetingPublic', MeetingPublic, 'MeetingPublic'],
	['MeetingConnection', MeetingConnection, 'MeetingConnection'],
	['MeetingJoined', MeetingJoined, 'MeetingJoined'],
	['MeetingState', MeetingState, 'MeetingState'],
	['MeetingMe', MeetingMe, 'MeetingMe'],
	['MeetingMessage', MeetingMessage, 'MeetingMessage'],
	['MeetingRecording', MeetingRecording, 'MeetingRecording'],
	['MeetingStatus', MeetingStatus, 'MeetingStatus'],
	['MeetingSettings', MeetingSettings, 'MeetingSettings'],
	['Schedule', Schedule, 'Schedule'],
	['SchedulePage', SchedulePage, 'SchedulePage'],
	['ScheduleRange', ScheduleRange, 'ScheduleRange'],
	['ScheduleHoliday', ScheduleHoliday, 'ScheduleHoliday'],
	['ScheduleOpenDay', ScheduleOpenDay, 'ScheduleOpenDay'],
	['ScheduleOverride', ScheduleOverride, 'ScheduleOverride'],
	['ScheduleState', ScheduleState, 'ScheduleState'],
	['ScheduleUse', ScheduleUse, 'ScheduleUse'],
	['HolidayDate', HolidayDate, 'HolidayDate'],
	['HolidayDatePage', HolidayDatePage, 'HolidayDatePage'],
	['HolidaySet', HolidaySet, 'HolidaySet'],
	['HolidaySetPage', HolidaySetPage, 'HolidaySetPage'],
	['HolidaySetYear', HolidaySetYear, 'HolidaySetYear'],
	['DID', DID, 'DID'],
	['DIDPage', DIDPage, 'DIDPage'],
	['InboundRule', InboundRule, 'InboundRule'],
	['InboundRulePage', InboundRulePage, 'InboundRulePage'],
	['CallFlow', CallFlow, 'CallFlow'],
	['CallFlowPage', CallFlowPage, 'CallFlowPage'],
	['CallFlowDetail', CallFlowDetail, 'CallFlowDetail'],
	['CallFlowFinding', CallFlowFinding, 'CallFlowFinding'],
	['CallFlowDocument', FlowDocument, 'CallFlowDocument'],
	['CallFlowVariable', CallFlowVariable, 'CallFlowVariable'],
	['CallFlowEdge', CallFlowEdge, 'CallFlowEdge'],
	['CallFlowLimits', CallFlowLimits, 'CallFlowLimits'],
	['CallFlowVersion', CallFlowVersion, 'CallFlowVersion'],
	['CallFlowVersionPage', CallFlowVersionPage, 'CallFlowVersionPage'],
	['CallFlowVersionDetail', CallFlowVersionDetail, 'CallFlowVersionDetail'],
	['CallFlowCatalogue', Catalogue, 'CallFlowCatalogue'],
	['CallFlowComponent', CallFlowComponent, 'CallFlowComponent'],
	['CallFlowTemplate', CallFlowTemplate, 'CallFlowTemplate'],
	['CallFlowSettings', CallFlowSettings, 'CallFlowSettings'],
	['CallFlowRun', CallFlowRun, 'CallFlowRun'],
	['CallFlowTraceEvent', CallFlowTraceEvent, 'CallFlowTraceEvent'],
	['IVRMenu', IVRMenu, 'IVRMenu'],
	['IVRMenuPage', IVRMenuPage, 'IVRMenuPage'],
	['IVROption', IVROption, 'IVROption'],
	['IVRGreeting', IVRGreeting, 'IVRGreeting'],
	['IVRLanguageRule', IVRLanguageRule, 'IVRLanguageRule'],
	['Site', Site, 'Site'],
	['SitePage', SitePage, 'SitePage'],
	['SiteSettings', SiteSettings, 'SiteSettings'],
	['SiteCode', SiteCode, 'SiteCode'],
	['SiteStatus', SiteStatus, 'SiteStatus'],
	['SiteRefusal', SiteRefusal, 'SiteRefusal'],
	['SiteEmergencyLine', SiteEmergencyLine, 'SiteEmergencyLine'],
	['SiteLineStatus', SiteLineStatus, 'SiteLineStatus'],
	['SiteLineTest', SiteLineTest, 'SiteLineTest'],
	['SiteDevice', SiteDevice, 'SiteDevice'],
	['SiteDevicePage', SiteDevicePage, 'SiteDevicePage'],
	['SitePhone', SitePhone, 'SitePhone'],
	['SitePhonePage', SitePhonePage, 'SitePhonePage'],
	['SiteDiscovered', SiteDiscovered, 'SiteDiscovered'],
	['SiteDiscoveredPage', SiteDiscoveredPage, 'SiteDiscoveredPage'],
	['AccountSettings', AccountSettings, 'AccountSettings'],
	['AuditEntry', AuditEntry, 'AuditEntry'],
	['AuditPage', AuditPage, 'AuditPage'],
	['Bootstrap', Bootstrap, 'Bootstrap'],
	['NavArea', NavArea, 'NavArea'],
	['NavEntry', NavEntry, 'NavEntry'],
	['NavTab', NavTab, 'NavTab'],
	['PanelAccess', PanelAccess, 'PanelPolicy'],
	['Department', Department, 'Department'],
	['DepartmentPage', DepartmentPage, 'DepartmentPage'],
	['Member', Member, 'Member'],
	['MemberPage', MemberPage, 'MemberPage'],
	['MemberSet', MemberSet, 'MemberSet'],
	['MemberRemoved', MemberRemoved, 'MemberRemoved'],
	['ImpersonationStatus', ImpersonationStatus, 'Impersonation'],
	['Me', Me, 'Me'],
	['PasswordChanged', PasswordChanged, 'PasswordChanged'],
	['RecoveryCodes', RecoveryCodes, 'RecoveryCodes'],
	['StepUp', StepUp, 'StepUp'],
	['TotpStart', TotpStart, 'TOTPStart'],
	['Recording', Recording, 'Recording'],
	['RecordingCut', RecordingCut, 'RecordingCut'],
	['RecordingPage', RecordingPage, 'RecordingPage'],
	['RecordingParty', RecordingParty, 'RecordingParty'],
	['RecordingMissingSide', RecordingMissingSide, 'RecordingMissingSide'],
	['RecordingPause', RecordingPause, 'RecordingPause'],
	['RecordingRule', RecordingRule, 'RecordingRule'],
	['RecordingRulePage', RecordingRulePage, 'RecordingRulePage'],
	['RecordingSettings', RecordingSettings, 'RecordingSettings'],
	['RecordingStorage', RecordingStorage, 'RecordingStorage'],
	['SpeechHit', SpeechHit, 'SpeechHit'],
	['SpeechHitPage', SpeechHitPage, 'SpeechHitPage'],
	['SpeechInstall', SpeechInstall, 'SpeechInstall'],
	['SpeechJobDone', SpeechJobDone, 'SpeechJobDone'],
	['SpeechLocalSettings', SpeechLocalSettings, 'SpeechLocalSettings'],
	['SpeechLocalStatus', SpeechLocalStatus, 'SpeechLocalStatus'],
	['SpeechModel', SpeechModel, 'SpeechModel'],
	['SpeechQueueItem', SpeechQueueItem, 'SpeechQueueItem'],
	['SpeechResult', SpeechResult, 'SpeechResult'],
	['SpeechSegment', SpeechSegment, 'SpeechSegment'],
	['SpeechServiceSettings', SpeechServiceSettings, 'SpeechServiceSettings'],
	['SpeechSettings', SpeechSettings, 'SpeechSettings'],
	['SpeechStatus', SpeechStatus, 'SpeechStatus'],
	['CallRecordingState', CallRecordingState, 'CallRecordingState'],
	['CatalogSection', CatalogSection, 'CatalogEntry'],
	['PermissionCatalog', PermissionCatalog, 'PermissionCatalog'],
	['Role', Role, 'Role'],
	['RolePage', RolePage, 'RolePage'],
	['AuthState', AuthState, 'AuthState'],
	['LinkInfo', LinkInfo, 'LinkInfo'],
	['LoginResult', LoginResult, 'LoginResult'],
	['Token', Token, 'Token'],
	['TokenCreated', TokenCreated, 'TokenCreated'],
	['TokenPage', TokenPage, 'TokenPage'],
	['Ended', Ended, 'Ended'],
	['PhonebookEntry', PhonebookEntry, 'PhonebookEntry'],
	['PhonebookEntryPage', PhonebookEntryPage, 'PhonebookEntryPage'],
	['PhonebookLookup', PhonebookLookup, 'PhonebookLookup'],
	['PhonebookImport', PhonebookImport, 'PhonebookImport'],
	['PhonebookSettings', PhonebookSettings, 'PhonebookSettings'],
	['LookupRequest', LookupRequest, 'LookupRequest'],
	['LookupMapping', LookupMapping, 'LookupMapping'],
	['LookupTemplate', LookupTemplate, 'LookupTemplate'],
	['LookupTemplatePage', LookupTemplatePage, 'LookupTemplatePage'],
	['LookupProvider', LookupProvider, 'LookupProvider'],
	['LookupProviderPage', LookupProviderPage, 'LookupProviderPage'],
	['LookupContact', LookupContact, 'LookupContact'],
	['LookupContactPage', LookupContactPage, 'LookupContactPage'],
	['LookupTest', LookupTest, 'LookupTest'],
	['WebCallerProfile', WebCallerProfile, 'WebCallerProfile'],
	['WebCallerPush', WebCallerPush, 'WebCallerPush'],
	['WebCallerSettings', WebCallerSettings, 'WebCallerSettings'],
	['PushSubscription', PushSubscription, 'PushSubscription'],
	['PushSubscriptionPage', PushSubscriptionPage, 'PushSubscriptionPage'],

	['Membership', Membership, 'Membership'],
	['PanelAccessRows', PanelAccessRows, 'PanelAccess'],
	['PasswordLink', PasswordLink, 'PasswordLink'],
	['Session', Session, 'Session'],
	['SessionPage', SessionPage, 'SessionPage'],
	['User', User, 'User'],
	['UserCreated', UserCreated, 'UserCreated'],
	['UserPage', UserPage, 'UserPage'],
	['Languages', Languages, 'Languages'],
	['SignInTotpStart', SignInTotpStart, 'TOTPStart'],
	['GroupMember', GroupMember, 'GroupMember'],
	['RingGroup', RingGroup, 'RingGroup'],
	['RingGroupPage', RingGroupPage, 'RingGroupPage'],
	['PagingGroup', PagingGroup, 'PagingGroup'],
	['PagingGroupPage', PagingGroupPage, 'PagingGroupPage'],
	['IntercomSettings', IntercomSettings, 'IntercomSettings'],
	['ExtensionChoice', ExtensionChoice, 'Extension'],
	['Queue', Queue, 'Queue'],
	['QueueAgent', QueueAgent, 'QueueAgent'],
	['QueueListItem', QueueListItem, 'QueueListItem'],
	['QueuePage', QueuePage, 'QueuePage'],
	['QueueCounters', QueueCounters, 'QueueCounters'],
	['QueueAgentCounts', QueueAgentCounts, 'QueueAgentCounts'],
	['QueueLiveSummary', QueueLiveSummary, 'QueueLiveSummary'],
	['QueueCaller', QueueCaller, 'QueueCaller'],
	['QueueLiveAgent', QueueLiveAgent, 'QueueLiveAgent'],
	['QueueLive', QueueLive, 'QueueLive'],
	['QueueChats', QueueChats, 'QueueChats'],
	['MyQueue', MyQueue, 'MyQueue'],
	['MyQueuePage', MyQueuePage, 'MyQueuePage'],
	['MyAgent', MyAgent, 'MyAgent'],
	['Call', Call, 'Call'],
	['CallLeg', CallLeg, 'CallLeg'],
	['CallSegment', CallSegment, 'CallSegment'],
	['CallPage', CallPage, 'CallPage'],
	['CallTraceStep', CallTraceStep, 'CallTraceStep'],
	['CallTraceStepPage', CallTraceStepPage, 'CallTraceStepPage'],
	['CallFilters', CallFilters, 'CallFilters'],
	['LiveCall', LiveCall, 'LiveCall'],
	['LiveCallPage', LiveCallPage, 'LiveCallPage'],
	['Overview', Overview, 'Overview'],
	['Extension', Extension, 'Extension'],
	['ExtensionPage', ExtensionPage, 'ExtensionPage'],
	['ExtensionList', ExtensionList, 'ExtensionList'],
	['ExtensionBulkCheck', ExtensionBulkCheck, 'ExtensionBulkCheck'],
	['Device', Device, 'Device'],
	['DevicePage', DevicePage, 'DevicePage'],
	['DeviceSecret', DeviceSecret, 'DeviceSecret'],
	['DeviceRegistrations', DeviceRegistrations, 'DeviceRegistrations'],
	['NumberEntry', NumberEntry, 'NumberEntry'],
	['NumberPage', NumberPage, 'NumberPage'],
	['FreeNumbers', FreeNumbers, 'FreeNumbers'],
	['NumberSpace', NumberSpace, 'NumberSpace'],
	['Provider', Provider, 'Provider'],
	['ProviderVariant', ProviderVariant, 'ProviderVariant'],
	['ProviderField', ProviderField, 'ProviderField'],
	['ProviderProfile', ProviderProfile, 'ProviderProfile'],
	['Trunk', Trunk, 'Trunk'],
	['TrunkDepartment', TrunkDepartment, 'TrunkDepartment'],
	['TrunkStatus', TrunkStatus, 'TrunkStatus'],
	['DestinationOption', DestinationOption, 'DestinationOption'],
	['OutboundRule', OutboundRule, 'OutboundRule'],
	['DryRun', DryRun, 'DryRun'],
	['DryRunTrunk', DryRunTrunk, 'DryRunTrunk'],
	['BlockedNumber', BlockedNumber, 'BlockedNumber'],
	['RefusedRange', RefusedRange, 'RefusedRange'],
	['Emergency', Emergency, 'Emergency'],
	['DepartmentEmergency', DepartmentEmergency, 'DepartmentEmergency'],
	['CallingSettings', CallingSettings, 'CallingSettings'],
	['CountryPlan', CountryPlan, 'CountryPlan'],
	['WebCallerCredentials', WebCallerCredentials, 'WebCallerCredentials'],
	['OwnDevice', OwnDevice, 'OwnDevice'],
	['MyCallerIDs', MyCallerIDs, 'MyCallerIDs'],
	['ShownCallerID', ShownCallerID, 'ShownCallerID'],
	['OwnDevicePage', OwnDevicePage, 'OwnDevicePage'],
	['OwnCall', OwnCall, 'OwnCall'],
	['OwnCallPage', OwnCallPage, 'OwnCallPage'],
	['CallMove', CallMove, 'CallMove'],
	['MonitorParty', MonitorParty, 'MonitorParty'],
	['MonitorSession', MonitorSession, 'MonitorSession'],
	['MonitorSessionPage', MonitorSessionPage, 'MonitorSessionPage'],
	['MonitorStarted', MonitorStarted, 'MonitorStarted'],
	['MonitorSettings', MonitorSettings, 'MonitorSettings'],
	['QueueSupervisor', QueueSupervisor, 'QueueSupervisor'],
	['QueueSupervisorPage', QueueSupervisorPage, 'QueueSupervisorPage'],
	['MonitorQueueItem', MonitorQueueItem, 'MonitorQueueItem'],
	['MonitorQueuePage', MonitorQueuePage, 'MonitorQueuePage'],
	['MonitorCaller', MonitorCaller, 'MonitorCaller'],
	['MonitorAgent', MonitorAgent, 'MonitorAgent'],
	['MonitorQueue', MonitorQueue, 'MonitorQueue'],
	['Wallboard', Wallboard, 'Wallboard'],
	['WallboardPage', WallboardPage, 'WallboardPage'],
	['WallboardNumbers', WallboardNumbers, 'WallboardNumbers'],
	['WallboardBoard', WallboardBoard, 'WallboardBoard'],
	['KioskLink', KioskLink, 'KioskLink'],
	['SwitchboardParty', SwitchboardParty, 'SwitchboardParty'],
	['SwitchboardCall', SwitchboardCall, 'SwitchboardCall'],
	['SwitchboardExtension', SwitchboardExtension, 'SwitchboardExtension'],
	['SwitchboardWaiting', SwitchboardWaiting, 'SwitchboardWaiting'],
	['SwitchboardAgent', SwitchboardAgent, 'SwitchboardAgent'],
	['Switchboard', Switchboard, 'Switchboard'],
	['Phone', Phone, 'Phone'],
	['PhonePage', PhonePage, 'PhonePage'],
	['PhoneProvisioning', PhoneProvisioning, 'PhoneProvisioning'],
	['PhoneConfig', PhoneConfig, 'PhoneConfig'],
	['PhoneFetch', PhoneFetch, 'PhoneFetch'],
	['PhoneFetchPage', PhoneFetchPage, 'PhoneFetchPage'],
	['DiscoveredPhone', DiscoveredPhone, 'PhoneDiscovered'],
	['DiscoveredPhonePage', DiscoveredPhonePage, 'PhoneDiscoveredPage'],
	['PhoneVendor', PhoneVendor, 'PhoneVendor'],
	['PhoneModel', PhoneModel, 'PhoneModel'],
	['ProvisioningSettings', ProvisioningSettings, 'ProvisioningSettings'],
	['SecurityEntry', SecurityEntry, 'SecurityEntry'],
	['SecurityEntryPage', SecurityEntryPage, 'SecurityEntryPage'],
	['SecurityStatus', SecurityStatus, 'SecurityStatus'],
	['SecurityCheck', SecurityCheck, 'SecurityCheck'],
	['SecuritySettings', SecuritySettings, 'SecuritySettings'],
	['SecurityEventPage', SecurityEventPage, 'SecurityEventPage'],
	['SecurityFeedPage', SecurityFeedPage, 'SecurityFeedPage'],
	['SecurityFeedAnswer', SecurityFeedAnswer, 'SecurityFeedAnswer'],
	['PasswordPolicy', PasswordPolicy, 'SecurityPasswordPolicy'],
	['WeakPasswordPage', WeakPasswordPage, 'SecurityWeakPasswordPage'],
	['CallLimitsAnswer', CallLimitsAnswer, 'SecurityCallLimitsAnswer'],
	['Country', Country, 'SecurityCountry'],
	['VoicemailBox', VoicemailBox, 'VoicemailBox'],
	['VoicemailBoxPage', VoicemailBoxPage, 'VoicemailBoxPage'],
	['VoicemailMyBox', VoicemailMyBox, 'VoicemailMyBox'],
	['VoicemailMyBoxPage', VoicemailMyBoxPage, 'VoicemailMyBoxPage'],
	['VoicemailMessage', VoicemailMessage, 'VoicemailMessage'],
	['VoicemailMessagePage', VoicemailMessagePage, 'VoicemailMessagePage'],
	['VoicemailGreeting', VoicemailGreeting, 'VoicemailGreeting'],
	['VoicemailGreetingPage', VoicemailGreetingPage, 'VoicemailGreetingPage'],
	['VoicemailSettings', VoicemailSettings, 'VoicemailSettings'],
	['VoicemailUsage', VoicemailUsage, 'VoicemailUsage'],
	['ParkedParty', ParkedParty, 'ParkedParty'],
	['ParkedCall', ParkedCall, 'ParkedCall'],
	['ParkSlot', ParkSlot, 'ParkSlot'],
	['ParkSlotPage', ParkSlotPage, 'ParkSlotPage'],
	['ParkingSettings', ParkingSettings, 'ParkingSettings'],
	['ConferenceRoom', ConferenceRoom, 'ConferenceRoom'],
	['ConferenceRoomPage', ConferenceRoomPage, 'ConferenceRoomPage'],
	['Participant', Participant, 'ConferenceParticipant'],
	['ConferenceLive', ConferenceLive, 'ConferenceLive'],
	['CallListEntry', CallListEntry, 'ConferenceCallEntry'],
	['Callee', Callee, 'ConferenceCallee'],
	['LiveRecording', LiveRecording, 'ConferenceLiveRecording'],
	['ConferenceSettings', ConferenceSettings, 'ConferenceSettings'],
	['Door', Door, 'Door'],
	['DoorPage', DoorPage, 'DoorPage'],
	['HotDeskDevice', HotDeskDevice, 'HotDeskDevice'],
	['HotDeskDevicePage', HotDeskDevicePage, 'HotDeskDevicePage'],
	['HotDeskSettings', HotDeskSettings, 'HotDeskSettings'],
	['HotDeskUser', HotDeskUser, 'HotDeskUser'],
	['FaxBox', FaxBox, 'FaxBox'],
	['FaxBoxPage', FaxBoxPage, 'FaxBoxPage'],
	['Fax', Fax, 'Fax'],
	['FaxPage', FaxPage, 'FaxPage'],
	['FaxLimits', FaxLimits, 'FaxLimits'],
	['FaxDetection', FaxDetection, 'FaxDetection'],
	['FaxDetectionPage', FaxDetectionPage, 'FaxDetectionPage'],
	['FaxSettings', FaxSettings, 'FaxSettings'],
	['AlertSettings', AlertSettings, 'AlertSettings'],
	['AlertTopic', AlertTopic, 'AlertTopic'],
	['AvailableRelease', AvailableRelease, 'AvailableRelease'],
	['MailPreview', MailPreview, 'MailPreview'],
	['MailTemplate', MailTemplate, 'MailTemplate'],
	['MailTemplateItem', MailTemplateItem, 'MailTemplateItem'],
	['MailTemplateItemPage', MailTemplateItemPage, 'MailTemplateItemPage'],
	['MailTemplateText', MailTemplateText, 'MailTemplateText'],
	['Parameter', Parameter, 'Parameter'],
	['ParameterPage', ParameterPage, 'ParameterPage'],
	['Standby', Standby, 'Standby'],
	['StandbyState', StandbyState, 'StandbyState'],
	['ServerClock', ServerClock, 'Clock'],
	['StorageArea', StorageArea, 'StorageArea'],
	['StorageDisk', StorageDisk, 'StorageDisk'],
	['StorageReport', StorageReport, 'StorageReport'],
	['StorageThresholds', StorageThresholds, 'StorageThresholds'],
	['UpdateResult', UpdateResult, 'UpdateResult'],
	['UpdateSettings', UpdateSettings, 'UpdateSettings'],
	['SSHStatus', SSHStatus, 'SSHStatus'],
	['SSHKey', SSHKey, 'SSHKey'],
	['OSView', OSView, 'OSView'],
	['OSStatusView', OSStatusView, 'OSStatusView'],
	['OSSettings', OSSettings, 'OSSettings'],
	['OSRestartHold', OSRestartHold, 'OSRestartHold'],
	['OSRestart', OSRestart, 'OSRestart'],
	['UpdateStatus', UpdateStatus, 'UpdateStatus'],
	['LiveChatLook', Look, 'LiveChatLook'],
	['LiveChatTexts', Texts, 'LiveChatTexts'],
	['LiveChatPrechat', Prechat, 'LiveChatPrechat'],
	['LiveChatLimits', Limits, 'LiveChatLimits'],
	['LiveChatWidget', Widget, 'LiveChatWidget'],
	['LiveChatWidgetPage', WidgetPage, 'LiveChatWidgetPage'],
	['LiveChatEmbed', Embed, 'LiveChatEmbed'],
	['LiveChatVisitor', Visitor, 'LiveChatVisitor'],
	['LiveChatVisitorPage', VisitorPage, 'LiveChatVisitorPage'],
	['LiveChatBlock', Block, 'LiveChatBlock'],
	['LiveChatBusyWidget', BusyWidget, 'LiveChatBusyWidget'],
	['LiveChatBusyWidgetPage', BusyWidgetPage, 'LiveChatBusyWidgetPage'],
	['LiveChatBlockedWaiting', BlockedWaiting, 'LiveChatBlockedWaiting']
];

/** The schemas of each file that PAIRS does not list, as "Export" for the openapi.json schema of the same name, else "Export=Schema" */
const FILE_PAIRS: Record<string, string[]> = {
	'accessibility.ts': ['AccessibilitySaved=Accessibility'],
	'shell/api.ts': [
		'Notification',
		'NotificationList=NotificationPage',
		'SessionInfo=Verify',
		'SearchRecordList=SearchPage'
	],
	'announcements.ts': [
		'AnnouncementRecording',
		'AnnouncementUse',
		'Announcement',
		'AnnouncementPage',
		'PromptSetUse',
		'PromptSet',
		'PromptSetPage'
	],
	'history.ts': ['HistoryEvent', 'HistoryEventPage'],
	'prompts.ts': [
		'PromptRecording',
		'PromptSound',
		'CataloguePrompt=Prompt',
		'CataloguePage=PromptPage',
		'PhoneRecording'
	],
	'appearance.ts': ['ThemePalette', 'Picture=AppearancePicture', 'Theme', 'Appearance'],
	'backups.ts': [
		'Backup',
		'BackupPage',
		'BackupOperation',
		'BackupStatus',
		'BackupSchedule',
		'BackupTarget',
		'BackupTargetPage',
		'BackupTargetTest',
		'RemoteBackup',
		'RemoteBackupPage',
		'FoundFile',
		'FoundFilePage',
		'FoundFilesChanged'
	],
	'bridges.ts': ['Bridge', 'BridgePage', 'BridgeWithCode', 'BridgeStatus'],
	'callflows.ts': [
		'FlowNode=CallFlowNode',
		'Published=CallFlowPublished',
		'Figures=CallFlowFigures',
		'Field=CallFlowField',
		'TemplatePage=CallFlowTemplatePage',
		'CheckResult=CallFlowCheckResult',
		'Secret=CallFlowSecret',
		'SecretPage=CallFlowSecretPage',
		'FromMenu=CallFlowFromMenu'
	],
	'callrules.ts': [
		'OutboundRulePage',
		'DryRunDestination',
		'BlockedNumberPage',
		'RefusedRangePage',
		'EmergencyHop',
		'EmergencyRoute',
		'EmergencyCaller',
		'EmergencySiteCallerID',
		'EmergencyLocation',
		'EmergencyPlace',
		'EmergencyPlaces',
		'CountryPlanPage'
	],
	'calls.ts': [
		'CallQuality',
		'MissedCallsSummary',
		'CallFilterChoice',
		'LiveParty',
		'CallFax',
		'OverviewDevice',
		'OverviewTrunk'
	],
	'certificates.ts': [
		'SourceState=CertificateStatus.sources[]',
		'ACMEState=CertificateStatus.acme',
		'CertificateStatus',
		'CertificateWaits',
		'Certificate'
	],
	'chat.ts': ['ChatParty', 'ChatSystemLine', 'ChatPerson', 'ChatAbilities'],
	'clicktocall.ts': ['ClickToCallPairing', 'ClickToCallProfile'],
	'discord.ts': [
		'DiscordServerRef',
		'DiscordBot',
		'DiscordBotPage',
		'DiscordServer',
		'DiscordServerPage',
		'DiscordVoiceChannel',
		'DiscordVoiceChannelPage',
		'DiscordRole',
		'DiscordRolePage',
		'DiscordChannel',
		'DiscordChannelPage',
		'DiscordCall',
		'DiscordChannelCalls',
		'DiscordTestResult'
	],
	'imports.ts': [
		'ImportCell',
		'ExtensionImport',
		'ImportedExtension=ExtensionImport.rows[]',
		'DIDImport',
		'ImportedDID=DIDImport.rows[]',
		'UserImport',
		'ImportedUser=UserImport.rows[]',
		'BulkChange'
	],
	'me.ts': ['OwnSecurityEventPage', 'SecurityEvent=OwnSecurityEventPage.items[]'],
	'extensions.ts': [
		'BulkVerdict=ExtensionBulkCheck.items[]',
		'FreeRange=NumberSpace.ranges[]',
		'DevicePasswords=POST /api/devices/passwords > data',
		'Destination'
	],
	'fax.ts': [
		'FaxPreview=POST /api/faxes/preview > data',
		'FaxAllowed',
		'FaxPrint',
		'FaxPrinter',
		'FaxPrinterPage',
		'FaxPrinterChoice',
		'FaxPrinterFound',
		'FaxPrinterTest',
		'FaxLineDetection',
		'FaxLineDetectionPage',
		'DIDFax',
		'PersonFax',
		'FaxMailSettings',
		'FaxMailMe'
	],
	'forwarding.ts': [
		'StatusValue=StatusProfile.status',
		'QueueMode=StatusProfile.queues',
		'StatusNames',
		'ExtensionStatus',
		'ExtensionStatusPage',
		'ForwardTarget',
		'ForwardRule',
		'ForwardRules',
		'CallForward',
		'CallForwards',
		'StatusProfile',
		'HoursStatuses',
		'Forwarding',
		'ForwardHours',
		'ForwardException',
		'ForwardExceptionPage',
		'StatusScheduleEntry',
		'StatusSchedulePage',
		'FeatureCode',
		'FeatureCodePage'
	],
	'home.ts': [
		'HomeAttentionItem',
		'HomePeopleFigure',
		'HomeLinesFigure',
		'HomeLiveCallsFigure',
		'HomeVersionFigure',
		'HomeFigures',
		'HomeActivityItem',
		'HomeSetupStep',
		'HomeSetupGuide',
		'ConsoleHome'
	],
	'identity.ts': [
		'OidcRedirectUrl=GET /api/settings/oidc/redirect-url > data',
		'SignInOptions',
		'SignedOut',
		'GroupRule',
		'OidcProviderIcon=OIDCProviderIcon',
		'OidcProvider=OIDCProvider',
		'OidcProviderPage=OIDCProviderPage',
		'OidcDiscovery=OIDCDiscovery',
		'LdapSettings=LDAPSettings',
		'LdapSync=LDAPSync',
		'LdapTest=LDAPTest'
	],
	'incoming.ts': ['IncomingStep', 'IncomingSchedule', 'IncomingPath', 'IncomingPathPage'],
	'livechat.ts': ['Destination', 'BlockPage=LiveChatBlockPage'],
	'logs.ts': [
		'ServerEvent=Event',
		'EventPage',
		'EventsPurged',
		'LogSettings',
		'CallRecordOutput',
		'CallRecordTest'
	],
	'mail.ts': ['MailSettings', 'OutboxEntry', 'OutboxPage'],
	'media.ts': [
		'MediaProfile',
		'MediaCodec',
		'ICEHostCandidate',
		'ToneZone',
		'MediaWarning',
		'MediaHeld',
		'MediaSettings',
		'MediaOverride',
		'MediaOverridePage',
		'ICEServers',
		'MusicClass',
		'MusicClassPage',
		'MusicFile',
		'MusicClassWithFiles',
		'MusicDepartment',
		'MusicDepartmentPage',
		'CallHandling'
	],
	'meetings.ts': [
		'Rights=MeetingRights',
		'Invitee=MeetingInvitee',
		'ParticipantPage=MeetingParticipantPage',
		'MessagePage=MeetingMessagePage',
		'Invited=MeetingInvited',
		'RecordingPage=MeetingRecordingPage'
	],
	'owndevices.ts': ['CallReply'],
	'parking.ts': ['Destination', 'MyParkedCall', 'MyParkedCallPage'],
	'passkeys.ts': [
		'PasskeyOptions',
		'Passkey',
		'PasskeyPage',
		'PasskeyAdded',
		'UserPasskey',
		'UserPasskeyPage'
	],
	'pbx.ts': ['PBXStatus', 'PBXApply', 'PBXRestart'],
	'people.ts': [
		'ReachCounts=PersonPage.counts',
		'PersonExtension',
		'PersonDevice',
		'PersonPresence',
		'Person',
		'PersonPage',
		'PersonDetail',
		'PersonCreated'
	],
	'phonebook.ts': ['PhonebookNumber'],
	'phones.ts': [
		'PhoneSettings=Phone.settings',
		'PhoneKey',
		'PhoneVendorPage',
		'PhoneModelPage',
		'DeskPhone',
		'DeskPhonePage',
		'DeviceSIP'
	],
	'presence.ts': [
		'PresenceEntry',
		'PresenceEntryPage',
		'DeviceKey',
		'DeviceKeys',
		'KeyTarget',
		'KeyTargetPage',
		'PresenceRules',
		'Favourite',
		'Favourites'
	],
	'queues.ts': ['Destination', 'QueueMissedCall', 'QueueMissedCallPage'],
	'reports.ts': [
		'ReportColumn',
		'ReportChoice',
		'ReportParam',
		'ReportDefinition',
		'ReportDefinitionPage',
		'ReportRow',
		'ReportResult',
		'ReportNamed',
		'ReportFilters',
		'ReportRecipient',
		'ReportSchedule',
		'ReportSchedulePage',
		'ReportRun',
		'ReportRunPage'
	],
	'ringgroups.ts': ['Destination'],
	'routepoints.ts': ['RoutePoint', 'RoutePointPage'],
	'schedules.ts': ['Destination'],
	'security.ts': [
		'SecurityEvent',
		'SecurityFeed',
		'WeakPassword=SecurityWeakPassword',
		'CallLimits=SecurityCallLimits',
		'DepartmentLimits=SecurityDepartmentLimits'
	],
	'settings.ts': ['GeneralSettings', 'NetworkSettings', 'NetworkSaved'],
	'signin.ts': ['EmailConfirmationInfo', 'SetupDone'],
	'sites.ts': ['SiteCountries'],
	'supervisor.ts': [
		'SupervisorLiveWaiting',
		'SupervisorLiveBoard',
		'SupervisorLiveSections',
		'SupervisorLiveCall',
		'SupervisorLiveQueue',
		'SupervisorLiveRingGroup',
		'SupervisorLiveAgentQueue',
		'SupervisorLivePerson',
		'SupervisorLiveAgent',
		'SupervisorLiveParkSlot',
		'SupervisorLiveParkedCall',
		'SupervisorLiveParkCodes',
		'SupervisorLivePersonPage'
	],
	'trunks.ts': [
		'ProviderPage',
		'Destination',
		'TrunkInputs',
		'SecondServer',
		'GenericSettings',
		'TrunkPage',
		'LineState',
		'LineStatePage',
		'TrunkTest',
		'TrunkEvent',
		'TrunkEventPage',
		'TrunkCalledPlace',
		'TrunkCalledPlacePage',
		'DIDList',
		'DestinationOptionPage'
	],
	'users.ts': [
		'ActiveSession',
		'ActiveSessionPage',
		'AppSession',
		'AppSessionPage',
		'AvatarState',
		'AppInvitation',
		'AppInvitationPage',
		'AppInvitationCreated',
		'EmailConfirmations'
	],
	'webhooks.ts': [
		'Webhook',
		'WebhookPage',
		'WebhookWithSecret',
		'DeliveryResponse',
		'Delivery',
		'DeliveryPage',
		'EventType',
		'EventTypePage'
	],
	'console.ts': ['Language=Bootstrap.lang.available[]', 'SessionPolicy=Bootstrap.session_policy'],
	'departments.ts': ['NamedLine=Department.lines_that_cannot_hide[]'],
	'lookup.ts': [
		'LookupStatus=LookupProvider.status',
		'LookupDevice=LookupContact.devices[]',
		'LookupOAuth',
		'LookupSearchProvider',
		'LookupSearchProviderPage'
	],
	'mobile-push.ts': ['Relay=MobilePushSettings'],
	'roles.ts': ['CatalogPermission=PermissionCatalog.permissions[]'],
	'speech.ts': [
		'SpeechRoleState=SpeechStatus.roles[]',
		'SpeechWord=SpeechSegment.words[]',
		'SpeechSpeaker=SpeechResult.speakers[]'
	],
	'themes.ts': [
		'DepartmentTheme',
		'ExtensionPolicy',
		'ExtensionDirectory',
		'TrustedKey=ExtensionTrustedKey',
		'PackageSigner=GET /api/packages/signers > data.items[]',
		'DirectoryCatalog=GET /api/packages/directories/{id}/catalog > data',
		'DirectoryEntry=GET /api/packages/directories/{id}/catalog > data.index.packages[]',
		'ThemeSignerSummary',
		'ThemeInstallConflict'
	]
};
/**
 * Console schemas that read a part of what openapi.json describes on
 * purpose (a picker needs an id and a name): what they name must be there
 * and as they say, the rest may be missing.
 */
const PARTS: Record<string, string[]> = {
	'hotdesk.ts': ['ExtensionChoice=Extension', 'DeviceChoice=Device'],
	'media.ts': ['DeviceBrief=Device', 'TrunkBrief=Trunk'],
	'recordings.ts': ['TrunkChoice=Trunk', 'RecordingsDeleted', 'CopyStays=RecordingCopyToLeave'],
	'ringgroups.ts': ['ExtensionChoicePage=ExtensionPage'],
	'themes.ts': ['ThemePackage', 'ActiveTheme']
};

/** What no table compares, and why: an export of those files is in FILE_PAIRS, PARTS, PAIRS or here */
const BUILDING_BLOCK = 'a building block of other schemas, not an answer';
const NOT_COMPARED: Record<string, Record<string, string>> = {
	'callflows.ts': { Config: "a step's settings, which depend on its kind: any object" },
	'client.ts': { Ok: BUILDING_BLOCK, TimeMs: BUILDING_BLOCK, TimeMsSet: BUILDING_BLOCK },
	'reports.ts': { Cell: 'a value of a report row, whose columns depend on the report: text, number or null' }
};

type Modules = Record<string, Record<string, unknown>>;

/** The exported valibot schemas of the files the tables above cover, by "file Export" */
const MODULES = import.meta.glob(['../../src/lib/api/*.ts', '../../src/lib/shell/api.ts'], {
	eager: true
}) as Modules;

const isSchema = (x: unknown) =>
	typeof x === 'object' && x !== null && (x as { kind?: string }).kind === 'schema';
const fileKey = (path: string) => (path.endsWith('/shell/api.ts') ? 'shell/api.ts' : path.split('/').pop()!);

/** Every file's schemas, by the file's key: the module that exports it and its name */
function schemasOf(modules: Modules): [file: string, name: string, schema: unknown][] {
	return Object.entries(modules).flatMap(([path, exports]) =>
		Object.entries(exports)
			.filter(([, x]) => isSchema(x))
			.map(([name, x]): [string, string, unknown] => [fileKey(path), name, x])
	);
}

/**
 * What is wrong with the way the tables cover the schemas of the modules:
 * an export no table names (a new schema, or one that was renamed), an
 * export two tables name, and an entry that names no export.
 */
function coverage(
	modules: Modules,
	listed: Set<unknown>,
	filePairs: Record<string, string[]>,
	parts: Record<string, string[]>,
	notCompared: Record<string, Record<string, string>>
): string[] {
	const out: string[] = [];
	const found = new Set<string>();
	for (const [file, name, schema] of schemasOf(modules)) {
		const key = `${file} ${name}`;
		found.add(key);
		const where = [
			listed.has(schema) && 'PAIRS',
			(filePairs[file] ?? []).some((e) => e.split('=')[0] === name) && 'FILE_PAIRS',
			(parts[file] ?? []).some((e) => e.split('=')[0] === name) && 'PARTS',
			name in (notCompared[file] ?? {}) && 'NOT_COMPARED'
		].filter(Boolean);
		if (where.length === 0)
			out.push(`${key}: in no table; add it to FILE_PAIRS, or to NOT_COMPARED with the reason`);
		if (where.length > 1) out.push(`${key}: in ${where.join(' and ')}`);
	}
	for (const [file, names] of Object.entries(filePairs))
		for (const e of names)
			if (!found.has(`${file} ${e.split('=')[0]}`)) out.push(`${file} ${e}: FILE_PAIRS names no schema`);
	for (const [file, names] of Object.entries(parts))
		for (const e of names)
			if (!found.has(`${file} ${e.split('=')[0]}`)) out.push(`${file} ${e}: PARTS names no schema`);
	for (const [file, names] of Object.entries(notCompared))
		for (const name of Object.keys(names))
			if (!found.has(`${file} ${name}`)) out.push(`${file} ${name}: NOT_COMPARED names no schema`);
	return out;
}

const rows = (table: Record<string, string[]>) =>
	Object.entries(table).flatMap(([file, names]) =>
		names.map((e): [string, string, string] => {
			const [name = e, schemaName = name] = e.split('=');
			return [file, name, schemaName];
		})
	);

/** The console schema an entry of a table names */
function exported(file: string, name: string): Valibot {
	const entry = Object.entries(MODULES).find(([path]) => fileKey(path) === file)?.[1][name];
	expect(entry, `${file} exports no ${name}`).toBeDefined();
	return entry as Valibot;
}

describe('the console schemas against openapi.json', () => {
	test.each(PAIRS)('%s takes exactly what openapi.json describes', (_name, schema, name) => {
		expect(drift(schema as Valibot, component(name))).toEqual([]);
	});

	test.each(rows(FILE_PAIRS))('%s %s takes exactly what openapi.json describes (%s)', (file, name, ref) => {
		expect(drift(exported(file, name), described(ref))).toEqual([]);
	});

	test.each(rows(PARTS))('%s %s takes a part of what openapi.json describes (%s)', (file, name, ref) => {
		expect(drift(exported(file, name), described(ref), '$', true)).toEqual([]);
	});
});

describe('every schema of the console is compared or has a reason', () => {
	const listed = new Set(PAIRS.map((p) => p[1]));

	test('src/lib/api and the shell', () => {
		expect(coverage(MODULES, listed, FILE_PAIRS, PARTS, NOT_COMPARED)).toEqual([]);
	});

	test('can fail: a new schema in no table, one in two, an entry for none', () => {
		const fresh = v.object({ id: v.string() });
		const modules: Modules = {
			'../../src/lib/api/calls.ts': { Fresh: fresh, Call, helper: () => 1 },
			'../../src/lib/shell/api.ts': { SessionInfo: v.object({}) }
		};
		expect(
			coverage(
				modules,
				listed,
				{ 'calls.ts': ['Call', 'Gone'], 'shell/api.ts': [] },
				{},
				{ 'shell/api.ts': { SessionInfo: 'x' } }
			)
		).toEqual([
			'calls.ts Fresh: in no table; add it to FILE_PAIRS, or to NOT_COMPARED with the reason',
			'calls.ts Call: in PAIRS and FILE_PAIRS',
			'calls.ts Gone: FILE_PAIRS names no schema'
		]);
	});
});

describe('the drift check can fail', () => {
	const user = User as unknown as Valibot & { entries: v.ObjectEntries };
	const open = component('User');
	const check = (s: unknown, o = open) => drift(s as Valibot, o);

	test('a member the console schema dropped', () => {
		const { email: _email, ...rest } = user.entries;
		expect(check(v.object(rest))).toEqual(['$.email: openapi.json has it, the console schema does not']);
	});

	test('an optional member openapi.json does not have (#148)', () => {
		expect(check(v.object({ ...user.entries, is_admin: v.optional(v.boolean()) }))).toEqual([
			'$.is_admin: the console schema has it, openapi.json does not'
		]);
	});

	test('optional where openapi.json requires it, nullable where it takes no null', () => {
		expect(
			check(v.object({ ...user.entries, email: v.optional(v.string()), username: v.nullable(v.string()) }))
		).toEqual([
			'$.email: required in openapi.json, optional in the console schema',
			'$.username: the console schema allows null, openapi.json does not'
		]);
	});

	test('a member deep in a list page', () => {
		const page = v.object({
			items: v.array(
				v.object({ ...user.entries, memberships: v.array(v.object({ department_id: v.string() })) })
			),
			total: v.number(),
			limit: v.number(),
			offset: v.number()
		});
		expect(check(page, component('UserPage'))).toContain(
			'$.items[].memberships[].role: openapi.json has it, the console schema does not'
		);
	});
});
