# Parity with 3CX

This file is generated from [parity/features.json](parity/features.json) by
`go run ./cmd/repotool parity --write` in `neopbx-server/`. Change the data file, not this one:
[parity/README.md](parity/README.md) says how.

Each row is one feature of 3CX V20 Update 10. Its status is planned, done, deferred by owner or
not applicable, and its phase is the build phase that delivers it. A row is done when the tests
it names exist and pass.

## Summary

| Status | Rows |
|---|---:|
| planned | 348 |
| done | 132 |
| deferred by owner | 27 |
| not applicable | 11 |
| total | 518 |

| Phase | Name | Rows | Done |
|---:|---|---:|---:|
| 0 | Foundation | 20 | 2 |
| 1 | Core calling | 78 | 33 |
| 2 | Web caller | 22 | 7 |
| 3 | Groups and call centre | 73 | 32 |
| 4 | Voicemail, recording, fax | 31 | 11 |
| 5 | Desk phones | 34 | 2 |
| 6 | Reports and logs | 29 | 21 |
| 7 | Security and system | 40 | 7 |
| 8 | Chat and messaging | 26 | 0 |
| 9 | Call flows and API | 31 | 1 |
| 10 | Speech and AI | 28 | 5 |
| 11 | Video meetings | 26 | 5 |
| 12 | Apps | 19 | 2 |
| 13 | Integration and switching | 8 | 1 |
| 14 | Remote sites and operations | 14 | 3 |
| 15 | Release readiness | 1 | 0 |
| none | deferred or not applicable | 38 | |

## Users and extensions (EXT)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| EXT-01 | Create user | planned | 1 | `go:TestNumberSpaceKeepsEveryNumberOnce`<br>`go:TestBulkCheckSaysWhatEachItemWouldDoAndMakesNothing`<br>`e2e:a person's page shows their extension and devices` | Extension sheet with the next free number, the person and the caller ID, and the extension on a person's page (docs/extensions.md, docs/people.md); the welcome mail and a mobile number belong to the accounts part. |
| EXT-02 | Extension number length | planned | 1 | `go:TestNumberSpaceShowsTheFreeRunsAndTheDepartmentsRange`<br>`e2e:the number plan shows the space, the free runs and what owns each number` | Numbers of 2 to 8 digits; a department range fixes the length in multi-company mode; the number plan page shows the space and its free runs. |
| EXT-03 | Assigned DIDs per user | done | 1 | `go:TestInboundCallToADIDRingsTheExtensionsDevices`<br>`go:TestDIDsListByDestination`<br>`go:TestAnImportMatchesADIDExactlyByA3CXMaskOrNotAtAll`<br>`e2e:adds an extension with the next free number, a DID and its caller ID, then deletes it`<br>`e2e:imports a CSV in 3CX layout after a preview of every row` | DIDs ticked in the extension sheet and listed on its page (docs/extensions.md). |
| EXT-04 | Outbound caller ID per user | done | 1 | `go:TestOutboundCallPresentsTheCallerIDInTheTrunksFormat`<br>`go:TestDryRunShowsTheRuleTrunkAndCallerID`<br>`e2e:adds an extension with the next free number, a DID and its caller ID, then deletes it` | Picked from the department's DIDs in the extension sheet; presented when it is one of the trunk's DIDs, else the trunk's main number. |
| EXT-05 | User picks outbound number | planned | 1 |  |  |
| EXT-06 | Statuses (profiles) | done | 1 | `go:TestStatusesAreSavedAndTemporaryOnesRevert`<br>`go:TestStatusAndForwardingRoutesFollowOwnershipAndDepartments`<br>`web:shows busy on a call, the own name of a custom status, and no form without the right to change`<br>`e2e:sets a status with a message for a while, and back`<br>`e2e:the live board shows statuses and opens an extension with its rules` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-07 | Custom status message | done | 1 | `go:TestStatusesAreSavedAndTemporaryOnesRevert`<br>`web:sets a temporary status with a message and says so`<br>`e2e:sets a status with a message for a while, and back` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-08 | Temporary status | done | 1 | `go:TestTemporaryStatusRevertsAtItsEnd`<br>`go:TestStatusesAreSavedAndTemporaryOnesRevert`<br>`web:sets a temporary status with a message and says so`<br>`e2e:sets a status with a message for a while, and back` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-09 | Forwarding rules per status | done | 1 | `go:TestInternalAndExternalCallersTakeTheirOwnRule`<br>`go:TestBusyRuleWhenTheExtensionTakesNoSecondCall`<br>`go:TestUnregisteredRuleWhenNoDeviceIsOnline`<br>`go:TestForwardToAnOutsideNumberKeepsTheRules`<br>`go:TestNoAnswerForwardsToAnotherExtensionWithAudio`<br>`go:TestDoNotDisturbForwardsAnOutsideCallerToAnOutsideNumber`<br>`web:"same for all callers" copies the internal target to external callers`<br>`e2e:forwards unanswered calls to my mobile, saved and still there after a reload` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-10 | No-answer timeout per status | done | 1 | `go:TestNoAnswerForwardsAfterTheStatusTime`<br>`go:TestNoAnswerForwardsToAnotherExtensionWithAudio`<br>`e2e:forwards unanswered calls to my mobile, saved and still there after a reload` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-11 | Ring my mobile simultaneously | done | 1 | `go:TestMobileRingsTogetherWithTheDevices`<br>`go:TestMyMobileRingsTooAndAcceptsWithOne`<br>`e2e:forwards unanswered calls to my mobile, saved and still there after a reload` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-12 | Confirm forwarded calls on the mobile | done | 1 | `go:TestMobileConfirmsWithOne`<br>`go:TestMyMobileRingsTooAndAcceptsWithOne`<br>`go:TestForwardingSettingsRoundTrip` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-13 | Accept multiple calls | done | 1 | `go:TestAcceptMultipleCallsRingsWhileOnACall`<br>`go:TestBusyRuleWhenTheExtensionTakesNoSecondCall`<br>`go:TestExtensionOnCallSeesAnsweredAndPlacedCalls` | Statuses and forwarding (docs/forwarding.md); the website docs page is still to come. |
| EXT-14 | Push per status | done | 2 | `go:TestForwardingSettingsRoundTrip`<br>`go:TestThePushOfTheCurrentStatusDecidesWhetherTheAppIsWoken`<br>`go:TestPushOffLeavesTheAppOutButNeverOfAnEmergencyCallBack`<br>`go:TestAStatusWithPushOffKeepsCallsFromItsBrowsers`<br>`go:TestAStatusWithPushOffLeavesTheAppOutButNotOfAnEmergencyCallBack`<br>`go:TestAnEmergencyCallBackRingsThroughDoNotDisturb`<br>`go:TestAnEmergencyCallBackRingsAMemberWhoseStatusRefusesGroupCalls`<br>`go:TestAQueueRingsTheMobileOnceAnOfferWhenTheAppIsKeptAsleep` | Holds for direct calls, ring groups, queues and browser pushes; an emergency call-back always gets through (docs/forwarding.md). |
| EXT-15 | Ignore ring group calls per status | done | 3 | `go:TestForwardingSettingsRoundTrip`<br>`go:TestRingGroupsLeaveOutMembersWhoseStatusRefusesThem`<br>`go:TestRingAllGroupLeavesOutAMemberInDoNotDisturb` | Stored per status (ignore_ring_group_calls); ring groups leave out a member whose status has it on, and one in do not disturb. |
| EXT-16 | Queue logout per status | planned | 3 | `go:TestForwardingSettingsRoundTrip` | Stored per status (queues keep, log_in, log_out); queues apply it on extension_status_changed. |
| EXT-17 | Forwarding exceptions | done | 3 | `go:TestExceptionsByCallerAndHours`<br>`e2e:adds an exception and a schedule time, and deletes both`<br>`go:TestExceptionsFollowTheOfficeHours`<br>`go:TestOwnTimesCanLeaveHolidaysOut`<br>`go:TestAReboundRingsTheExtensionWhenNobodyAnswers`<br>`go:TestOfficeHoursKeepNobodyFromAnEmergencyCallBack`<br>`go:TestAnExceptionByOfficeHoursReboundsAndLeavesAnEmergencyCallBackAlone`<br>`e2e:an exception follows the office hours, goes to a queue and comes back unanswered` | Exceptions by caller, DID, days and hours, or by the department's office hours, breaks and holidays, with rebound (docs/forwarding.md). |
| EXT-18 | Exception destinations | done | 3 | `go:TestExceptionsAreKeptInOrder`<br>`web:a target becomes a form and back unchanged`<br>`e2e:an exception follows the office hours, goes to a queue and comes back unanswered` | Extension, voicemail, queue, ring group, menu, call flow, fax box, my mobile and outside number. |
| EXT-19 | Personal office hours | planned | 3 |  |  |
| EXT-20 | Auto status switching | done | 3 | `go:TestScheduleChangesTheStatusInTheDepartmentsZone`<br>`go:TestAStatusFollowsTheOfficeHours`<br>`e2e:the status changes with the office hours` | A status schedule per extension, and a status per state of the department's office hours. |
| EXT-21 | Boss and secretary screening | planned | 3 |  |  |
| EXT-22 | Forwarding evaluation order | planned | 3 | `go:TestExceptionsByCallerAndHours` | Exceptions come before the status rules now; Boss-Secretary and allowed direct callers come with EXT-21. |
| EXT-23 | Missed call email | planned | 1 |  |  |
| EXT-24 | Per-user language and prompt set | planned | 7 |  |  |
| EXT-25 | Per-user recording mode | planned | 4 | `go:TestDecideFollowsTheRules`<br>`go:TestAlwaysRuleRecordsTheCallInStereo`<br>`go:TestNeverAndNoRuleRecordNothing`<br>`go:TestRecordingRulesKeepDepartmentsApart`<br>`e2e:adds a rule for an extension, turns it off and deletes it` | Recording rules per extension, queue, trunk, department and server (always, on demand, never; all, external, inbound, outbound, internal, emergency) are built in docs/recording.md; waits for the website docs page. |
| EXT-26 | Recording rights per user | done | 4 | `go:TestRecordingsAreSeenByTheirPartiesAndTheirDepartment`<br>`e2e:sees only the recordings of calls of their own extension, and cannot delete`<br>`go:TestANewRecordingIsMailedToThePeopleWhoAskedForIt`<br>`e2e:the link of the mail about a new recording opens it only after the sign-in, and only their own` | Own recordings without a permission, recording.view and recording.delete per department, and a mail with a link to each new recording (#414). The transcript stays in the console. |
| EXT-27 | Recording protection | planned | 4 | `go:TestProtectedExtensionIsNotRecordedByOthers`<br>`go:TestDecideFollowsTheRules` | An extension rule with protect keeps others from recording the extension; waits for the website docs page. |
| EXT-28 | Per-user transcription | planned | 10 |  | Recording transcripts are a server setting (speech.md); the per-extension switch is #602. |
| EXT-29 | View rights per user | planned | 3 | `go:TestAnExtensionSeesItsDepartmentThePublishedAndTheSharedOnes` | Presence visibility follows presence.view, published departments and per-department shares. |
| EXT-30 | Hide in phonebook | done | 2 | `go:TestAHiddenExtensionIsInNoDirectory` | Hide in the phonebook on the extension (docs/phonebook.md). |
| EXT-31 | Enable/disable extension | planned | 1 |  |  |
| EXT-32 | SRTP mode per extension | planned | 1 | `go:TestPartHoldsADeviceThatCannotMeetARequiredSettingToEmergencyCalls`<br>`go:TestMediaSettingsThroughTheAPI` | SRTP per device kind and per device is built (docs/media.md). |
| EXT-33 | Network restrictions per extension | planned | 1 |  |  |
| EXT-34 | E911 location per user | planned | 1 |  |  |
| EXT-35 | Allow hot desking | planned | 3 | `e2e:a simple PIN is refused before it is sent`<br>`e2e:sets her own PIN on My status`<br>`go:TestHotDeskingNeedsAnAllowedExtensionAndKeepsThePINToItsPerson`<br>`web:a PIN is 4 to 12 digits, not one digit repeated and not a run`<br>`web:a simple PIN is refused before it is sent, a good one is saved and said` | Per-extension permission and PIN for hot desking on the Hot desking page; people set their own PIN on My status. |
| EXT-36 | SSO and 2FA per user | done | 0 | `go:TestAnAdminLinksAnAccountToAProviderByHand`<br>`go:TestWhoLinksAnAccountByHand`<br>`go:TestAnAdminLinksAnAccountToTheDirectoryByHand`<br>`go:TestAnAdminRemovesOnePasskey`<br>`go:TestPasskeysOfOthersFollowTheDepartment`<br>`e2e:the sign-in method links the account to a person of a provider`<br>`e2e:removing one passkey says when it is the only way to sign in` | Any OIDC provider or an LDAP directory; the second factor can be required for the whole server. |
| EXT-37 | Credentials | done | 1 | `go:TestDevicePasswordIsShownOnceAndRevealNeedsAStepUp`<br>`go:TestNewPasswordsForSeveralDevicesStayInTheCallersDepartment`<br>`e2e:adds a device and shows its SIP login once, again after a step-up, and a new one`<br>`e2e:makes new SIP passwords for the devices of the selected extensions and shows each once`<br>`web:puts user, password, server and transport into the QR text` | Device logins shown once with Copy and a QR code, shown again after a step-up, made new per device or for every device of several extensions at once; voicemail PINs are set with voicemail. |
| EXT-38 | Personal call and meeting link name | planned | 11 |  |  |
| EXT-39 | Calendar and contacts sync toggles | deferred by owner | none |  | Status and contacts can be set through the API and lookup providers instead. |
| EXT-40 | User tags | planned | 1 |  |  |
| EXT-41 | CSV import and export | done | 1 | `go:TestExtensionImportReadsThe3CXLayoutInTheCallersDepartment`<br>`go:TestAccountImportGivesNoMoreThanTheImporterMay`<br>`go:TestAccountsExportIsSafeInASpreadsheetAndSorted`<br>`go:TestReadsWhatSpreadsheetsWrite`<br>`go:TestImportsCheckFirst`<br>`go:TestBulkExtensionsAreAllOrNothing`<br>`go:TestBulkCheckSaysWhatEachItemWouldDoAndMakesNothing`<br>`web:checks the file, names the refused cell and imports only the good rows`<br>`e2e:imports a CSV in 3CX layout after a preview of every row`<br>`e2e:exports the filtered list as CSV in 3CX layout`<br>`e2e:imports people, changes them together and exports the list` | Extensions and accounts from a CSV in 3CX's documented layout or NeoPBX's own, through the API, the command line and the console, with a check of every row first; both lists export as CSV. Tested with a made-up file: a real 3CX export is the acceptance step. |
| EXT-42 | Multi-edit | done | 1 | `go:TestBulkExtensionChangeStaysInTheCallersDepartment`<br>`go:TestBulkExtensionChangeIsAllOrNothing`<br>`go:TestBulkAccountChangeStaysInTheCallersDepartment`<br>`e2e:changes the selected extensions together, and none when one cannot take it`<br>`go:TestBulkForwardingAndGreeting`<br>`e2e:changes where the selected extensions forward calls and their greeting` | Several extensions at once: department, on or off, outside calls, showing the number, ring time, the forwarding of a status and the voicemail greeting; several people at once: sign-in, department and role. |
| EXT-43 | Directory sync from Microsoft 365 and Google Workspace | deferred by owner | none |  | LDAP sync and OIDC sign-in are built instead. |
| EXT-44 | Avatar | planned | 1 |  |  |
| EXT-45 | DATEV integration flag | deferred by owner | none |  | Generic lookup providers, webhooks, LDAP and OIDC are built instead. |
| EXT-46 | Cap on the number of users | planned | 1 |  | A configurable limit; there is no licence. |

## Departments and roles (ROLE)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| ROLE-01 | Departments | planned | 0 |  |  |
| ROLE-02 | Publish department to all | planned | 0 | `go:TestMultiCompanyModeKeepsEveryCompanyToItself` | Published departments and presence shares decide BLF subscriptions and the presence API. |
| ROLE-03 | Department call routing | planned | 3 |  |  |
| ROLE-04 | Role: User | planned | 0 |  |  |
| ROLE-05 | Role: Receptionist | planned | 0 |  |  |
| ROLE-06 | Role: Supervisor | planned | 0 |  |  |
| ROLE-07 | Role: Department Administrator | planned | 0 |  |  |
| ROLE-08 | Role: Manager | planned | 0 |  |  |
| ROLE-09 | Role: Owner (department) | planned | 0 |  |  |
| ROLE-10 | Role: System Administrator | planned | 0 |  |  |
| ROLE-11 | Role: System Owner | planned | 0 |  |  |
| ROLE-12 | Rights matrix | planned | 0 |  |  |
| ROLE-13 | Separate report and recording rights | planned | 0 | `go:TestRecordingsAreSeenByTheirPartiesAndTheirDepartment`<br>`go:TestRecordingRulesKeepDepartmentsApart` | recording.view, recording.delete and recording.edit are separate from the report permissions and scoped per department. |
| ROLE-14 | Multi-company mode | planned | 0 | `go:TestReachesKeepsCompaniesApart`<br>`go:TestDiallingAnotherCompanysExtensionIsUnknown`<br>`go:TestAForwardNeverCrossesCompanies`<br>`go:TestARecordInUseDoesNotMoveToAnotherCompany` | Calls keep to their company at call time (engine Routing.Reaches, #365 #368); records in use do not move to another company (#384); the fax side of #493 is open. |

## Phones and devices (PHN)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| PHN-01 | Auto-provisioning | planned | 5 | `go:TestGoldenFiles`<br>`go:TestAPhoneGetsItsFilesInTheVendorsOrder`<br>`go:TestASnomPhoneProvisionsRegistersAndResyncs`<br>`go:TestPhonesAreStoredWithTheirDepartmentAndSealedAdminPassword`<br>`go:TestASnomPhoneProvisionsFromTheDatabaseThroughThePhonesListener`<br>`e2e:adds a phone with a scanned MAC address on a new desk phone device, then deletes it` | Engine, store, phones' listener, console pages and goldens for four vendors (docs/provisioning.md); website docs page missing. |
| PHN-02 | Provisioning through vendor redirect services | planned | 5 | `go:TestTheYealinkRPSClient`<br>`go:TestRedirectGivesTheServiceThePhonesOwnURL`<br>`go:TestTheRedirectServiceFollowsANewURLAMoveAndADelete` | Yealink RPS client built and kept in step on rotate, move and delete (#247); Snom SRAPS has no public API reference (#222). |
| PHN-03 | Plug and play discovery | planned | 5 | `go:TestPnPAnswersASubscribeWithTheURL`<br>`go:TestAFoundPhoneGetsNothingUntilItIsAdded`<br>`go:TestAPnPFloodPushesOutOnlyItself`<br>`e2e:adds a found phone with its model and MAC address filled in` | SIP PnP answered by the server, the phones found on the page Devices, Found on the network. Next to Asterisk on one host the listener cannot open port 5060 (#226), and the console says so. |
| PHN-04 | DHCP option 66 | planned | 5 | `go:TestTheMACPath` | The MAC path /provisioning/mac/ serves under the first-contact rules. |
| PHN-05 | Manual configuration | planned | 5 | `go:TestNewDeviceSaysWhereToRegister`<br>`e2e:adds a device and shows its SIP login once, again after a step-up, and a new one` | A generic SIP device shows server, port, transport, user, auth name, password and a QR code on the extension page; phones get the manual member of GET /api/phones/{id}/provisioning; the SBC address comes with phase 14. |
| PHN-06 | Connection path | planned | 5 |  | NAT handling (automatic, off, ICE) per device kind and per device is on Settings › Media (docs/media.md); provisioning the path into the phone is open. |
| PHN-07 | Secure provisioning | planned | 5 | `go:TestRefusalsLookAlike`<br>`go:TestDeviceCertificates`<br>`go:TestTheFirstContactRules`<br>`go:TestAResyncOpensAShortWindowForThePhonesAddressOnly`<br>`go:TestBehindAnUntrustedProxyTheAddressRulesFailClosed`<br>`go:TestThePhonesListenersServeOnlyProvisioningAndAskForACertificate` | Per-phone tokens, device certificates on the phones' own HTTPS port, address-bound resync windows, fail closed behind untrusted proxies. |
| PHN-08 | Phones page | planned | 5 | `e2e:lists every Fernhill desk phone, set up automatically or by hand, and axe finds nothing`<br>`e2e:is added by hand, shows its values with the password only after the password again, and switches to automatic set-up`<br>`go:TestEveryDeskPhoneIsInTheList`<br>`go:TestDeskPhonesStayInTheirDepartment`<br>`go:TestAPhoneSetUpByHandSwitchesToAutomaticAndStaysTheSameDevice`<br>`web:adds a phone with a scanned MAC address on the extension's desk phone`<br>`go:TestDeviceRegistrationsFollowTheEndpointEvents` | Console page /phones: list of every desk phone (provisioned and set up by hand), add sheet with capabilities and Another phone, by-hand page, phone page, fetch log; registration of each device live on the extension's page; website docs page missing. |
| PHN-09 | Bulk phone actions | planned | 5 |  |  |
| PHN-10 | Move phone | planned | 5 |  |  |
| PHN-11 | Switch template | planned | 5 |  |  |
| PHN-12 | View configuration | planned | 5 |  | GET /api/phones/{id}/config renders the files with passwords replaced; shown on the phone's console page. |
| PHN-13 | Phone web console access | planned | 5 | `e2e:shows a phone's facts and keys, and its URL only after the password again` | A unique admin password per phone in GET /api/phones/{id}/provisioning, behind a step-up in the console. |
| PHN-14 | Per-phone settings | planned | 5 | `go:TestAPhonesFirmwareAndLogServerAreHeldToTheRules`<br>`go:TestTheCatalogSaysWhichSettingsAModelCarries`<br>`e2e:sets the firmware and the log server under More settings, and a log server outside is refused` | Codecs, SRTP, TLS, DTMF and NAT per device are media overrides (docs/media.md); language, time zone, tones, VLAN, LLDP, phone book, firmware, log server, paging groups and the transfer method are on the phone's sheet. Ringtone, backlight, screensaver and date format are open. |
| PHN-15 | Firmware library | planned | 5 |  |  |
| PHN-16 | Per-phone firmware exception | planned | 5 |  |  |
| PHN-17 | Firmware schedule | planned | 5 |  |  |
| PHN-18 | Phone templates | planned | 5 |  |  |
| PHN-19 | Phone logo | planned | 5 |  |  |
| PHN-20 | Directory refresh interval | planned | 5 |  |  |
| PHN-21 | Queue ringtones | planned | 5 |  |  |
| PHN-22 | DND key remap | planned | 5 | `go:TestDeviceLookupUnsealsThePasswordAndReadsTheExtensionAndKeys` | A status key (kind status) dials the code of its status on every model. Not built yet: the phone's own DND button. |
| PHN-23 | BLF keys | planned | 5 | `e2e:adds a BLF key, moves it up and removes it again`<br>`go:TestAChangeOfModelChangesTheFiles`<br>`go:TestDeviceKeysBelongToTheirPersonAndShowOnlyWhatTheyMaySee`<br>`go:TestKeysAreCheckedNumberedAndKeptInOrder`<br>`go:TestNewKeysTellThePhoneAndOpenNoWindow` | Line, BLF, speed dial, DTMF, intercom, voicemail, park, queue login and status keys, expansion modules. Provisioning writes the device's keys and tells the phone when they change. |
| PHN-24 | Default BLF transfer method | done | 5 | `go:TestTheTransferMethodReachesEachMakersFile` | Blind or attended for every phone and per phone, on Yealink, Snom and Grandstream desk phones; a real phone has to confirm it. |
| PHN-25 | Hot desking phones | planned | 5 | `go:TestAPhoneLogsInWithTheCodeAndThePINAndOutWithTheCodeAlone`<br>`go:TestASharedDeskPhoneRingsForWhoLoggedIn`<br>`go:TestWrongPINsLockTheExtensionOut` | Shared desk phones log in with *77*&lt;extension> and PIN, out with *77*; the endpoint stays dev-&lt;id>, the directory and Asterisk follow the person; provisioning of the person's keys is open. |
| PHN-26 | Hot desking admin | done | 5 | `e2e:changes the logout time of a desk`<br>`e2e:shows a login made elsewhere at once, because the server pushes it`<br>`go:TestParkingConferenceAndHotDeskMessagesReachWhoMaySeeThem`<br>`e2e:lists the shared phones, who is logged in and the dial code, and axe finds nothing`<br>`e2e:logs Jonas in at the free desk and out again`<br>`e2e:shares a new desk phone and stops sharing it`<br>`go:TestOnlyDeskPhonesAreSharedAndALoginNeedsThePermission`<br>`go:TestTheLogoutTimeLogsThePhoneOutOnceADay`<br>`web:only desk phones, adapters and SIP devices that are not shared yet can be shared`<br>`web:the logout time and who is logged in` | Hot desking page with who is logged in, log in or out remotely and a daily logout time. |
| PHN-27 | DECT | planned | 5 |  |  |
| PHN-28 | ATAs (FXS) | planned | 5 |  |  |
| PHN-29 | Door phones, PA, conference phones | planned | 5 |  |  |
| PHN-30 | Router phones | planned | 14 |  |  |
| PHN-31 | Supported vendors | planned | 5 | `e2e:lists the supported phones with their capabilities and what each vendor leaves unconfirmed` | Yealink, Snom, Fanvil and Grandstream built; the console lists what each still has to confirm on a real phone. |
| PHN-32 | Hotel phones | deferred by owner | none |  | The hotel and PMS module is left out for now. |
| PHN-33 | Multicast paging config | planned | 5 |  |  |
| PHN-34 | Headset integration | planned | 12 |  |  |
| PHN-35 | Desk phone control from the client | planned | 5 |  |  |
| PHN-36 | Desk phones in every installation | planned | 5 |  | No edition gates: every installation can add desk phones. |

## Trunks, gateways, bridges and number handling (TRK)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| TRK-01 | SIP trunk from template | done | 1 | `go:TestPlusnetAndTelekomTemplatesHaveNoGaps`<br>`e2e:adds a line from a known provider with only the fields the provider names`<br>`web:a template sends only the fields its variant names, and the first number as main number`<br>`go:TestGermanTemplatesFollowTheirGuides`<br>`go:TestEveryBlockOfNumbersHasItsOwnLine`<br>`e2e:sets up an account with one login per block as one line per block` | Guided Add trunk: country, provider search, variant, the template fields in the provider words, its notes as hints. |
| TRK-02 | Supported provider list | planned | 1 |  |  |
| TRK-03 | Generic trunks | done | 1 | `go:TestTrunksDIDsAndRules`<br>`e2e:adds a line by hand and refuses a port that is none`<br>`web:a generic trunk sends every setting, lists split`<br>`go:TestALineRegistersAWholeBlockOfNumbersAtOnce`<br>`go:TestAnOrdinaryRegistrationIsRefusedWhereABlockIsExpected` | Generic SIP trunks by registration or by address, every field in the console, API and CLI. |
| TRK-04 | Auth types | planned | 1 |  |  |
| TRK-05 | Registrar, proxy, alternative proxy | planned | 1 | `go:TestTelekomTrunkTakesItsProxyTimersAndProfile`<br>`go:TestGenericTrunkTakesAProxyAndTheInboundNumbersPlace` | Registrar and outbound proxy from templates, on generic trunks and in astconf; no alternative proxy yet. |
| TRK-06 | DNS NAPTR/SRV failover | planned | 1 |  |  |
| TRK-07 | Main number and default route | done | 1 | `go:TestUnknownDIDGoesToTheDefaultOrIsRefused`<br>`e2e:sends calls to numbers nobody has to an extension, and back to refusing them (#347)` | Main number and default destination of a trunk in the API, CLI and the trunk page. |
| TRK-08 | DID list | done | 1 | `go:TestTrunksDIDsAndRules`<br>`go:TestNumberImportStaysInTheCallersDepartment`<br>`e2e:imports numbers from a German spreadsheet and leaves out the refused row` | DIDs through the API, the command line and the Numbers page: one, a range, or a CSV of up to 1000 with trunk, department and destination. |
| TRK-09 | Simultaneous call limit | planned | 1 | `go:TestTrunkCallLimit`<br>`go:TestTrunkCallLimitSendsTheNextCallToTheNextTrunk` | Per trunk and per department, in the engine; inbound over the limit is refused busy. |
| TRK-10 | Allow inbound/outbound | planned | 1 |  |  |
| TRK-11 | Trunk media options | planned | 1 |  |  |
| TRK-12 | Trunk transport and SRTP | planned | 1 | `go:TestApplyDeviceFollowsTheProfileOrHoldsTheDevice`<br>`go:TestRestrictionsKeepHeldTrunksAndDevicesForEmergencyCallsOnly`<br>`e2e:a trunk gets settings of its own and the defaults again` | SRTP and TLS off, optional or required for trunks and per trunk are built (docs/media.md); a trunk that cannot meet a required setting keeps emergency calls only. |
| TRK-13 | Header mapping | planned | 1 |  |  |
| TRK-14 | Limit trunk to department | done | 1 | `go:TestDepartmentRulesAndTrunkAssignments`<br>`e2e:departments and their limits are saved and shown`<br>`e2e:a manager sees the lines Support may use and cannot change them` | Trunks belong to the server; each names the departments that may use it, each with its own call limit. |
| TRK-15 | Call source identification | planned | 1 |  |  |
| TRK-16 | Trunk status | done | 1 | `go:TestParseRegistrations`<br>`go:TestTrunkRegisterNeedsAsterisk`<br>`go:TestRealAsteriskSendsARegisterAgain`<br>`e2e:lists the lines with their state in words, and axe finds nothing`<br>`e2e:shows the state, says plainly why the test could not run, and axe finds nothing` | Live registration state, calls up and last error in the list and on the trunk page; Test registration sends a new REGISTER. |
| TRK-17 | SIP trunk checker | planned | 1 | `go:TestRealnetSetupProbeAndSmokeAgainstTheSimulator` | neopbx-server realnet probe runs the checklist of docs/provider-templates.md against a generic trunk (registration, where the dialled number arrives, the caller ID form); API route and console page to come. |
| TRK-18 | Provider template builder | planned | 1 |  |  |
| TRK-19 | Twilio trunk setup | planned | 1 |  |  |
| TRK-20 | SMS/MMS over trunk | planned | 8 |  |  |
| TRK-21 | WhatsApp voice trunk | deferred by owner | none |  | The message channel interface is built so this becomes an adapter later. |
| TRK-22 | VoIP gateways | planned | 5 |  |  |
| TRK-23 | Bridges between two servers | planned | 1 | `go:TestPairingTwoServersInTwoSteps`<br>`go:TestBridgePrefixDialsTheOtherServer`<br>`go:TestBridgeRefusesACallThatCameBack`<br>`go:TestBridgeCarriesCallsBothWaysBetweenTwoServers`<br>`go:TestBridgeWithoutExposedNumbersRefusesAPageAndRingsAnExtension`<br>`go:TestABridgeWithoutExposedNumbersReachesOnlyThePeopleKinds`<br>`go:TestBridgePairsTwoServersThroughTheAPI`<br>`e2e:pairs with the code of another server` | Bridges with pairing codes, prefixes, exposed numbers, caller ID, loop protection and limits are built (docs/bridges.md); outbound rules naming a bridge and the dry run are open. |
| TRK-24 | Presence over bridges | done | 1 | `go:TestAKeyShowsTheOtherServersExtension`<br>`go:TestABridgeSharesOnlyTheStatesOfWhatItReaches`<br>`go:TestTheOtherSideShowsWhatIsShared`<br>`go:TestAFloodOverABridgeIsDropped`<br>`go:TestAnOutboundRuleNamesABridge` | Free, ringing or busy of the extensions a bridge reaches, off by default per bridge, for the keys of phones on the other server (docs/bridges.md). |
| TRK-25 | Inbound DID routing | done | 1 | `go:TestInboundCallToADIDRingsTheExtensionsDevices`<br>`go:TestDIDCallFromTheSimulatorRingsTheExtension`<br>`go:TestDIDRangeAddsEveryNumberOrNone`<br>`e2e:a number's page changes where calls go in place, with a preview, and saves it`<br>`e2e:adds a range of numbers in one go, and refuses one the wrong way round`<br>`go:TestTheIncomingPathSaysWhereTheCallGoes`<br>`web:lists what the number space holds and picks a destination as {kind, id}`<br>`go:TestATrunkCannotReachTheDIDOfAnotherTrunk` | DIDs one by one or as a range, each to a destination from the number space, reached only through their own trunk; CSV import is TRK-08. |
| TRK-26 | Inbound rules with hours | planned | 3 |  |  |
| TRK-27 | Caller ID rules | done | 1 | `go:TestInboundRulesPickByTheCallersNumber`<br>`e2e:an inbound rule sends callers of a pattern to an extension`<br>`web:caller patterns follow the server: anonymous, *, digits with a * at the start or end` | Inbound rules by caller pattern per DID; office hours are TRK-26. |
| TRK-28 | Outbound rules | done | 1 | `go:TestDepartmentRulesAndTrunkAssignments`<br>`go:TestDryRunShowsTheRuleTrunkAndCallerID`<br>`go:TestOutboundRulesTakeANewOrder`<br>`e2e:the move buttons change the order on the server, and the focus stays on the rule`<br>`e2e:dragging a rule onto another puts it there`<br>`e2e:a rule added in the sheet takes a number, as Try a number shows, and is deleted after asking`<br>`go:TestARuleWithoutUsableTrunksPassesToTheNext`<br>`go:TestAnE164NumberMatchesRulesWrittenAsDialled` | Ordered rules on prefix, length, extensions and department, reordered by drag or keyboard, with Try a number; a rule without a usable trunk passes to the next. |
| TRK-29 | Five routes per rule | done | 1 | `go:TestDepartmentRulesAndTrunkAssignments`<br>`go:TestAnOutboundRuleSendsACallOverABridgeWhenOurLineFails`<br>`go:TestNoRuleSendsAnEmergencyCallOrAHelpLineOverABridge`<br>`go:TestThisServerDecidesWhatTheOtherSidePlacesHere`<br>`go:TestAnOutsideCallLeavesOverTheOtherServersLine`<br>`e2e:a rule tries five trunks in order, a bridge among them, and takes no sixth (#347, #443)` | Up to five trunks or bridges per rule, strip and prepend, and what the rule's calls show. The other server allows outside calls per bridge, off by default. |
| TRK-30 | Route failover logic | planned | 1 | `go:TestOutboundFailsOverOn503ButNotOn486`<br>`go:TestOutboundFailsOverOn503AndNotOn486` | Failover on 5xx, 408 and no answer, not on busy or refused; skips unregistered trunks. |
| TRK-31 | Caller ID reformatting | planned | 1 | `go:TestAnOutboundRuleSetsTheNumberItsCallsShow`<br>`go:TestARulesNumberNeverShowsOnAnEmergencyCallOrAHelpLine`<br>`go:TestARulesCallerIDIsANumberOfItsLines`<br>`e2e:a rule sets the number its calls show, as Try a number says (#346)` | An outbound rule sets the number its calls show: the extension's, the trunk's main number or one of its lines' numbers (#346). Ordered rules with patterns per trunk, inbound and outbound, to come. |
| TRK-32 | E.164 processing | planned | 1 | `go:TestGermanDialledNumbersBecomeE164`<br>`go:TestGermanNumbersInEveryProviderFormat`<br>`go:TestNumbersOfTheCountriesOfIssue1858` | E.164 everywhere; country data in numbering/countries, sixteen countries. |
| TRK-33 | Call types | planned | 1 |  |  |
| TRK-34 | Hide caller ID per call | planned | 1 | `go:TestAnonymousCallHidesTheCallerID`<br>`go:TestAnonymousCallHidesTheNumberAtTheSimulator` | #31# from the country data, or anonymous per call through the API. |
| TRK-35 | Number blacklist | done | 1 | `go:TestBlockedCallerNeverRings`<br>`go:TestBlockedNumberNeverReachesATrunk`<br>`e2e:blocks a number pattern and unblocks it after asking` | Blocked numbers and patterns, inbound, outbound or both, per server or department. |
| TRK-36 | Allowed country codes | done | 1 | `go:TestBlockedRefusedAndBarredNumbersNeverReachATrunk`<br>`go:TestTheCallGuardRefusesCountriesBeforeAnyTrunk`<br>`go:TestCallLimitsFollowTheServerAndTheDepartment`<br>`e2e:gives a department its own limit and takes it away again`<br>`go:TestCallLimitsHoldOnRealCalls`<br>`go:TestAForwardToAnOutsideNumberMeetsTheCallLimits`<br>`go:TestCallLimitsHoldOnForwardedCalls`<br>`go:TestEveryPathCountsAgainstTheSameLimit`<br>`e2e:refuses a range of numbers and allows it again after asking (#347)` | Refused ranges (premium rate by default) and national-only barring per extension, and allowed countries per server and department in the call guard (docs/security.md); the console lists and edits refused ranges. Every trunk leg meets the call guard in Call.DialTrunk: dialled, click to call, transfers, forwards, my mobile and DIDs that point outside (#461). |
| TRK-37 | Emergency numbers | done | 1 | `go:TestEmergencyCallFromABarredExtensionTakesTheEmergencyRoute`<br>`go:TestEveryFormOfAnEmergencyNumberReachesTheEmergencySink`<br>`go:TestNumbersThatOnlyLookLikeAnEmergencyNumberAreNotOne`<br>`go:TestInternationalFormsOfAnEmergencyNumberAreEmergencyCalls`<br>`go:TestFailsafeTakesExactlyTheEnginesEmergencyNumbers`<br>`go:TestEmergencyCallFromABarredDeviceThroughTheEngine`<br>`go:TestCountriesNameTheirEmergencyNumbers`<br>`e2e:the emergency tab names the numbers, warns that the emergency trunk is off, and tries 112`<br>`web:with every trunk off it warns that emergency calls cannot go out`<br>`go:TestFailsafeFromTheStorePlacesEmergencyCalls`<br>`go:TestPartRoutesEmergencyCallsWithoutAServerTrunk`<br>`go:TestAnEmergencyCallGoesOutWhileTheStoreHangs`<br>`go:TestACallWithoutDirectoryGoesToTheFailsafe`<br>`go:TestEveryFormOfACountrysEmergencyNumberIsAnEmergencyCall`<br>`go:TestEveryCountrysEmergencyNumbersPassTheLimits`<br>`go:TestEmergencyNumbersOfOtherCountriesReachTheEmergencySink` | Emergency calls skip every rule and limit; server and department routes, numbers from the country plan, a warning and a dry run in the console. |
| TRK-38 | Emergency notifications | planned | 8 |  |  |
| TRK-39 | E911 geolocation | planned | 1 |  |  |
| TRK-40 | Outbound calls out of hours | planned | 3 |  |  |
| TRK-41 | Microsoft Teams Direct Routing | deferred by owner | none |  | Generic SIP trunks over TLS are built instead. |
| TRK-42 | Billing codes | planned | 1 |  |  |

## Call handling basics (CALL)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| CALL-01 | Blind transfer | done | 1 | `go:TestBlindTransferByThePhone`<br>`go:TestBlindTransferByTheCaller`<br>`go:TestBlindTransferFollowsTheTransferrersRights`<br>`go:TestBlindTransferByAPhone`<br>`go:TestInboundCallTransferredToAnOutsideNumber`<br>`go:TestCallControlRoutes`<br>`go:TestCallControlForSomeoneElse`<br>`e2e:the live board shows who talks to whom and opens the transfer drawer` | From phones, the web caller, the live board, the API and the command line (docs/transfers.md). Dial codes belong to CALL-23. |
| CALL-02 | Attended transfer | done | 1 | `go:TestAttendedTransferByThePhone`<br>`go:TestJoinCallsThroughTheAPI`<br>`go:TestJoinWithARingingCallTransfersBlind`<br>`go:TestAttendedTransferByAPhone`<br>`go:TestAttendedTransferWhoseReferToNamesTheTarget`<br>`go:TestAReplacesTheEngineCannotJoinIsRefused`<br>`go:TestAttendedTransferToACallThatStillRings`<br>`go:TestAttendedTransferToARingingCallTheExtensionMayNoLongerReach`<br>`go:TestAttendedTransferWithTheTargetInReferTo`<br>`go:TestAttendedTransferToAConsultationCallThatStillRings`<br>`go:TestAnEmergencyCallBelongsToItsParties`<br>`web:a call is controlled for whoever holds it and joined through the person on both` | From phones, the web caller, the API and the command line; the live board's transfer sheet connects two calls of one person (docs/transfers.md). |
| CALL-03 | Transfer back on busy | done | 1 | `go:calls/transfer_test.go > TestBlindTransferRingsTheTransferrerBack`<br>`go:engine/transfer_test.go > TestBlindTransferRingsTheTransferrerBack`<br>`go:TestBlindTransferWithoutRingBackEndsTheCall`<br>`go:TestCallHandlingSettings`<br>`e2e:the hold and transfer settings save and show after a reload` | Ring back after no answer, busy or unavailable, with the transfer ring time, under Settings > Server. |
| CALL-04 | Divert | planned | 1 |  |  |
| CALL-05 | Hold and music on hold | done | 1 | `go:TestPhoneHoldIsJournalledAsSegments`<br>`go:calls/transfer_test.go > TestHoldThroughTheAPI`<br>`go:engine/transfer_test.go > TestHoldThroughTheAPI`<br>`go:TestHoldPlaysMusicToTheOtherSide`<br>`go:TestMusicPartSetsTheDevicesClass`<br>`go:TestDepartmentClassReachesItsDevicesAndKeepsTheClass`<br>`go:TestHoldPlaysTheUploadedClassOfTheHoldingPhone`<br>`e2e:a call is held, gets a third person and merges with another from the live board`<br>`e2e:the hold and transfer settings save and show after a reload` | Hold from phones, the live board and the API plays the department's class, else the default class (docs/media.md). |
| CALL-06 | New call / second line | planned | 1 | `go:TestCallWaitingAndSwitchingBetweenCalls` | A device takes several calls and switches with hold; the web caller's second line is phase 2. |
| CALL-07 | Park orbits | done | 3 | `e2e:adds a slot, changes how many calls it holds and deletes it`<br>`e2e:codes that start each other are refused; the limit is saved after the password again`<br>`go:TestParkNumbersAndCodesResolve`<br>`go:TestTheRetrieveCodeTakesTheCallOneExtensionParked`<br>`web:the park and retrieve codes may not start each other` | Slots with a capacity are park orbits; park by transfer to *00*&lt;slot>, take with *10*&lt;slot> or *10*&lt;slot>*&lt;extension>; console page Parking. |
| CALL-08 | Shared parking | done | 3 | `e2e:lists the seeded slots, no parked calls and the dial codes, and axe finds nothing`<br>`e2e:shows with its slot and who parked it, and Take says why the phone does not ring`<br>`go:TestABlindTransferToASlotParksTheCallAndDiallingTheSlotTakesIt`<br>`go:TestAPhoneParksACallAndAnotherDialsTheSlot`<br>`go:TestTheLampsAreSetAgainAfterAReconnect`<br>`web:a new slot sends everything, an edit only what changed`<br>`web:the calls that wait come oldest first, with their slot` | Shared slots as internal numbers with a BLF hint and lamp; park by REFER or API, take by dialling or on the Parking page. |
| CALL-09 | Park auto-pickup | done | 3 | `e2e:adds a slot, changes how many calls it holds and deletes it`<br>`go:TestAParkedCallComesBackToTheParkerWhenItsTimeIsUp`<br>`go:TestAParkedCallComesBackToTheParkersPhone` | A parked call comes back to the parker or the slot's return destination after its timeout; then Next (forwarding, voicemail). |
| CALL-10 | Parking MOH per department | done | 3 | `go:TestASlotWithItsOwnMusicPlaysIt`<br>`go:TestASlotWithoutAClassPlaysItsDepartmentsMusic` | Each slot plays its own music on hold class, or its department's class (docs/parking.md, docs/media.md). |
| CALL-11 | Max parked calls | done | 3 | `e2e:codes that start each other are refused; the limit is saved after the password again`<br>`go:TestAFullSlotRefusesTheTransferAndThePhoneKeepsItsCall`<br>`go:TestTheParkingSettingsRefuseCodesThatHideEachOther` | Slot capacity and the server-wide max_parked_calls setting. |
| CALL-12 | Directed and group pickup | done | 3 | `go:TestDirectedPickupTakesTheCallThatRingsAtTheExtension`<br>`go:TestGroupPickupTakesTheCallThatRangLongest`<br>`go:TestDirectedPickupAcrossDepartmentsIsRefused`<br>`go:TestPickupFollowsTheDepartmentsRuleAndCallControl`<br>`go:TestDirectedPickupFromABLFKeyConnectsTheCaller`<br>`go:TestGroupPickupByCodeConnectsTheCaller`<br>`go:TestPickupFromAnotherDepartmentIsRefused`<br>`web:saves the pickup rule, and the shares only when they changed`<br>`e2e:Support’s pickup rule changes and goes back, and axe finds nothing` | *20*&lt;ext> and *20* in the engine; who may pick up is a rule per department (presence.md). |
| CALL-13 | Intercom | planned | 3 | `go:TestIntercomCodeCallsTheExtensionWithAutoAnswerAndTalksBothWays`<br>`go:TestIntercomFollowsTheScope`<br>`go:TestIntercomToAnExtensionInAnEmergencyCallIsBusy`<br>`go:TestIntercomAsksThePhoneToAnswerAndTalksBothWays`<br>`e2e:changes the intercom code and who may call whom, then back` | Intercom code (*90 on a fresh installation, a row of the dial code table) and an extension, auto-answer headers per vendor from ringgroups/autoanswer.json, scope off, department or everyone; never reaches an emergency call. |
| CALL-14 | Paging group | planned | 3 | `go:TestPagePutsEveryDeviceIntoOneBridgeListenOnly`<br>`go:TestPageNeverReachesAMemberInAnEmergencyCall`<br>`go:TestPageRefusesCallersWhoMayNotPage`<br>`go:TestPageCarriesTheCallersVoiceOneWayToEveryPhone`<br>`e2e:adds a paging group that only listed people may page` | Paging groups: one-way audio to every member device through one bridge, senders everyone, department or listed, busy devices left out unless set, never an emergency call. |
| CALL-15 | Multicast paging | planned | 3 |  | Multicast paging is configured on the phones by provisioning (PHN-33); the server side pages over SIP (CALL-14). |
| CALL-16 | Ad hoc conference in call | done | 2 | `go:calls/transfer_test.go > TestMergeMakesAConferenceOfThree`<br>`go:engine/transfer_test.go > TestMergeMakesAConferenceOfThree`<br>`go:TestAPartyAddedToACall`<br>`go:TestAnOutsidePartyAddedToACall`<br>`go:TestAddPartyMakesACallOfThree`<br>`go:TestAPartyWhoDoesNotJoinLeavesTheCall`<br>`e2e:a call is held, gets a third person and merges with another from the live board` | Merge of two calls, or a person or outside number added directly, with hold in the call of three (docs/transfers.md). More than three belong to CALL-17 and CALL-18. |
| CALL-17 | Conference shortcut | done | 3 | `e2e:mutes a person and says so`<br>`e2e:shows who is in the room, moderators first, and who speaks`<br>`e2e:shows who was called and is not there, calls them again and calls a number in`<br>`e2e:starts and stops a recording where the rule allows it`<br>`go:TestAConferenceIsRecordedAfterEveryoneHeardTheNotice`<br>`go:TestAConferenceRoomsRecordingAndCallsStayInItsDepartment`<br>`go:TestAMailboxDoesNotJoinARoom`<br>`go:TestAModeratorMutesLocksRemovesAndEnds`<br>`go:TestARecordedConferenceCallsAPersonOutside`<br>`go:TestARoomCallsANumberForWhoeverAsked`<br>`go:TestARoomCallsOnlyWhatThePersonMayCall`<br>`go:TestAnInvitedExtensionJoinsWhenItAnswers`<br>`go:TestThreePhonesMeetInAConferenceRoom`<br>`web:people show as speaking, muted or listening, moderators first` | Rooms with live participants and the state of everyone called: call an extension or an outside number in with your own outbound rules, call again, mute one or all, remove, lock, record by the room's rule, end. |
| CALL-18 | Scheduled audio conference | done | 3 | `e2e:lists the seeded rooms, opens one with its settings, and axe finds nothing`<br>`e2e:sets who a room calls when it opens`<br>`go:TestACallListTakesOnlyPeopleARoomMayCall`<br>`go:TestAConferenceRoomAsksForItsPIN`<br>`go:TestAScheduleCallsNobodyWithoutItsPersonsRights`<br>`go:TestAScheduleKeepsToTheTimeAndTheLimitPerDay`<br>`go:TestAScheduledRoomCallsItsPeopleOnceWhenItOpens`<br>`go:TestAScheduledRoomTakesNobodyOutsideItsTimes`<br>`go:TestThePINDecidesTheRoleAndThreeWrongPINsEndTheCall`<br>`web:the form refuses what the server would`<br>`web:the opening times go between the local fields and RFC 3339 in the zone` | Dial-in rooms with participant and moderator PINs, opening times and music; the room calls its list of extensions and numbers when it opens. |
| CALL-19 | Conference DTMF relay | done | 3 | `e2e:adds a room with a PIN, refuses a simple one first, and deletes the room`<br>`go:TestKeysMuteOneselfAndLetAModeratorLockTheRoom`<br>`go:TestKeysPassToTheOthersWhenTheRoomSaysSo` | A room passes keys on (dtmf_passthrough) or uses them for its own controls. |
| CALL-20 | On-demand recording | planned | 4 | `go:TestControlThroughTheEngineLoop`<br>`go:TestPausedSpanHoldsNoAudio`<br>`go:TestPausedSpanOfARecordingHoldsNeitherParty` | Start, stop, pause and resume by dial codes (*1, *2) and POST /api/calls/{id}/recording are built; no record button in the web caller yet. |
| CALL-21 | Stereo recording | planned | 4 | `go:TestAlwaysRuleRecordsTheCallInStereo`<br>`go:TestMergeLinesTracksUpByTheirOffsets`<br>`go:TestRecordingHoldsEachPartyInItsOwnChannel` | Calls of two are recorded with a channel per party through snoop channels; calls of three are mixed. |
| CALL-22 | Music on hold files and playlists | planned | 1 | `go:TestMusicOnHoldLinksTheMusicPack`<br>`go:TestUploadedClassPlaysItsFilesInOrder`<br>`go:TestUploadsThatAreNoMusicAreRefused`<br>`go:TestMusicOnHoldThroughTheAPI`<br>`e2e:a class made with its order of play takes an uploaded file` | Uploaded classes through the converter, shuffled or in order, with their files reordered, are built (docs/media.md). |
| CALL-23 | Dial codes | planned | 3 | `go:TestFeatureCodesRunTheirHandler`<br>`go:TestStatusDialCodeSetsDoNotDisturb`<br>`go:TestTheDialCodeFollowsTheFeatureCodeTable`<br>`go:TestTheSettingsKeepTheCodesApart` | Feature code table and engine.Features; status codes *30 to *35, pickup *20*, park *00*, retrieve *10* and hot desking *77* done; the rest add their codes. |
| CALL-24 | Call control by dial codes from the mobile | planned | 3 |  |  |
| CALL-25 | Echo test | planned | 1 |  |  |
| CALL-26 | Operator extension | planned | 1 |  |  |
| CALL-27 | Barge, listen, whisper | done | 3 | `go:TestListenHearsBothAndNobodyHearsTheSupervisor`<br>`go:TestWhisperReachesOnlyTheAgent`<br>`go:TestBargeJoinsAllThree`<br>`go:TestEmergencyCallIsNeverListenedTo`<br>`go:TestListenLetsTheSupervisorHearBothAndNobodyHearTheSupervisor`<br>`go:TestWhisperReachesTheAgentAndNotTheCaller`<br>`go:TestBargeLetsAllThreeHearEachOther`<br>`go:TestListenInNeedsTheEngineAnExtensionAndAMode`<br>`e2e:the owner listens in, switches to Join and stops on the live board` | Listen, whisper and barge by dial code, from the live calls and the queue monitor and through the API; never on emergency calls (docs/supervisor.md). |
| CALL-28 | Call takeover | planned | 1 |  |  |
| CALL-29 | Max call duration | done | 1 | `go:TestTheCallGuardEndsAnOutsideCallAtItsMaximumDuration`<br>`go:TestTheCallGuardEndsInternalAndIncomingCallsAtTheirMaximumDuration`<br>`go:TestCallLimitsHoldOnRealCalls` | Outside calls end after the call guard's longest outside call, internal and incoming calls after the longest internal or incoming call (off by default); emergency calls never (docs/security.md). |
| CALL-30 | Loop protection | done | 1 | `go:TestForwardLoopsEnd`<br>`go:TestForwardChainsEndAfterTheLimit`<br>`go:TestForwardRefusesLoopsAndEndsAfterMaxForwards` | Forwards refuse a destination the call was at and end after 5 (engine.MaxForwards); queues use the same count later. |
| CALL-31 | Codec priority for apps | planned | 12 |  | Apps have their own codec order on Settings › Media (docs/media.md); the app itself is a later phase. |
| CALL-32 | Video calls | planned | 2 |  |  |

## Queues, ring groups and call centre (QUE)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| QUE-01 | Ring group | done | 3 | `go:TestRingGroupsInTheStore`<br>`go:TestUnansweredRingGroupCallGoesToTheNoAnswerDestination`<br>`go:TestRingGroupRoutes`<br>`go:TestRingAllGroupTheFirstMemberToAnswerTakesTheCall`<br>`e2e:adds a ring group: members ordered with the keyboard, a no-answer destination`<br>`go:TestARingGroupOutsideItsOfficeHoursSendsItsCallsOn`<br>`go:TestARingGroupKeepsItsOfficeHours` | Ring groups with number, department, members, ring time, no-answer destination and office hours with closed, break and holiday destinations: API, CLI, console, engine (docs/ring-groups.md). |
| QUE-02 | Ring group strategies | planned | 3 | `go:TestRingAllRingsEveryMemberAndTheFirstAnswerWins`<br>`go:TestPrioritisedHuntRingsMembersInTheirOrder`<br>`go:TestHuntStartsAtAMemberPickedAtRandomAndWrapsAround`<br>`go:TestRingGroupHuntRingsTheNextMemberWithAudio` | Ring all, hunt (random start) and prioritised hunt as ring group strategies; paging is its own kind of group (paging groups); multicast paging is provisioning's. |
| QUE-03 | Queue basics | planned | 3 |  | Queue, number, department, ring time, maximum wait and its destinations are built (docs/queues.md); destinations per office-hours mode wait for office hours. |
| QUE-04 | Polling strategies | done | 3 | `go:TestEveryStrategyOffersInItsOrder`<br>`go:TestRoundRobinGoesOnAfterTheLastAgentOffered`<br>`go:TestLoad200CallersAnd50Agents`<br>`go:TestQueueCallerHearsMusicUntilTheNextAgentAnswers`<br>`web:reads a queue and sends it back unchanged`<br>`e2e:a new queue is made with its agent, changed and deleted` |  |
| QUE-05 | Skill-based routing | done | 3 | `go:TestSkillsRingTheBestLevelThatIsFree`<br>`go:TestSkillsEscalateToTheNextLevelWhenTheBestIsBusy`<br>`web:split lists and tell skill strategies apart`<br>`e2e:a new queue is made with its agent, changed and deleted` |  |
| QUE-06 | Escalation modes | done | 3 | `go:TestEscalationPicksTheLevels`<br>`go:TestTimeDrivenEscalationAddsTheNextLevel` |  |
| QUE-07 | Intro prompt | planned | 3 |  | Plays through the prompt resolver (queues.PromptPlayer); the call tests hear it as a tone, a call test with the sound packs is open. |
| QUE-08 | Queue MOH and language | planned | 3 | `go:TestMusicOnHoldKeepsTheClassAQueuePlays` | Music on hold class and prompt language per queue are built, and a class a queue plays is not deleted; a class picker on the queue sheet and a call test with the sound packs are open. |
| QUE-09 | Comfort prompts | planned | 3 |  | Plays through the prompt resolver; the console takes the order as a comma list for now. |
| QUE-10 | Position announcement | done | 3 | `go:TestQueueCallerHearsTheirPosition`<br>`go:TestQueuePromptsPlayFromTheSoundPack` | Said through the prompt resolver from the sound pack, with the number in the caller's language. |
| QUE-11 | Estimated wait time | planned | 3 |  | Built (queues.estimatedWait), said through the prompt resolver. |
| QUE-12 | No-answer prompt | planned | 3 |  |  |
| QUE-13 | Holiday prompt | planned | 3 |  |  |
| QUE-14 | Queue callback | planned | 3 |  | Callback on request and after the maximum wait, prefix and failed count are built; the failed-callback mail is open. |
| QUE-15 | Callback on request | done | 3 | `go:TestQueueCallbackRingsTheAgentAndThenTheCaller`<br>`go:TestQueuePromptsPlayFromTheSoundPack` | Offered with its key and confirmed through the prompt resolver from the sound pack; the callback rings the agent first, then the caller. |
| QUE-16 | Caller recording consent | done | 4 | `go:calls/recording_test.go > TestAnnouncementPlaysBeforeTheRecordingStarts`<br>`go:recording/recorder_test.go > TestAnnouncementPlaysBeforeTheRecordingStarts`<br>`go:TestObjectionKeyKeepsTheCallUnrecorded`<br>`go:TestQueueRulesMatchTheQueuesOfTheJournal`<br>`go:TestACallerWhoAgreesIsRecorded`<br>`go:TestNoRecordingWithoutTheCallersKey`<br>`go:TestOnlyAQueueRuleAsksTheCallerToAgree`<br>`go:TestOnAQueueCallbackOnlyThePersonCalledBackAgrees` | Queue rules play a notice with an objection key, or ask the caller to agree with a key first (notice_optin, #416). |
| QUE-17 | Wrap-up time | done | 3 | `go:TestWrapUpHoldsTheAgentBack`<br>`e2e:a new queue is made with its agent, changed and deleted` |  |
| QUE-18 | Max callers in queue | done | 3 | `go:TestAFullQueueSendsCallersOn`<br>`go:TestQueueSettingsAreChecked` |  |
| QUE-19 | Priority queue | done | 3 | `go:TestAnAgentInTwoQueuesServesTheHigherPriorityFirst`<br>`go:TestPriorityCallersWaitAhead` |  |
| QUE-20 | SLA time | done | 3 | `go:TestSLABreachIsFlaggedAndCounted`<br>`web:add the service level when the queue has one` |  |
| QUE-21 | Queue notifications | planned | 3 |  | Open: mails to supervisors. |
| QUE-22 | Auto logout on missed calls | done | 3 | `go:TestAgentsWhoMissCallsAreLoggedOut`<br>`go:TestTheEnginesLogoutIsStoredWithAnAuditEntry` |  |
| QUE-23 | Queue supervisors (managers) | planned | 3 |  | Queue supervisors log agents in and out, start breaks, watch the queue monitor and wallboards and listen in (docs/supervisor.md); notifications and queue voicemail are open. |
| QUE-24 | Agent login/logout | planned | 3 |  | *62 and *63 with a queue number, My queues and the live view are built; BLF and login by status or office hours are open. |
| QUE-25 | Statistics reset schedule | done | 3 | `go:TestCountersResetAtMidnight`<br>`go:TestNextReset`<br>`go:TestManualResetClearsTheCounters` |  |
| QUE-26 | Chat assignment | planned | 8 |  |  |
| QUE-27 | Shared voicemail box | planned | 4 |  |  |
| QUE-28 | Web call link for queues and ring groups | planned | 11 |  |  |
| QUE-29 | Per-queue transcription | planned | 10 |  | Recording transcripts are a server setting (speech.md); the per-queue switch is #602. |
| QUE-30 | Abandoned calls follow-up | planned | 3 |  |  |
| QUE-31 | Queue panel | planned | 3 |  | The queue monitor (callers, agent states, listen-in sessions) is built (docs/supervisor.md); the panel of the web caller is open. |
| QUE-32 | Wallboard | done | 3 | `go:TestWallboardsAndTheirKioskLink`<br>`go:TestQueueSupervisorRoutesKeepDepartmentsApart`<br>`web:says who waits, the longest wait, the service level and the day in sentences`<br>`e2e:lists the seeded wallboards and opens one full size`<br>`e2e:a wallboard is made, its kiosk link shows only the board, and it is deleted`<br>`e2e:the wallboard follows the queue live` | Wallboards of one or more queues with a read-only kiosk link (docs/supervisor.md). |
| QUE-33 | Switchboard / receptionist view | done | 3 | `e2e:sets a colleague’s status from the board and shows the list in one line each`<br>`go:TestNobodyIsPutOnACallToAHelpLineBySomeoneElse`<br>`go:TestSupervisorLiveBoardLiveCallsQueuesParkingAndActionsAcrossRolesAndSessions`<br>`go:TestSwitchboardShowsTheExtensionsAndTheAgentsQueues` | The live board: presence, calls, waiting calls, divert, transfer, pick up, park and take back, set the status of others, a compact view of the team. |
| QUE-34 | Mobile queue management | planned | 12 |  |  |
| QUE-35 | SLA alerting | planned | 3 |  | SLA breaches are flagged live and counted; alerts to supervisors are open. |
| QUE-36 | Queue loop protection | done | 3 | `go:TestQueuesThatWouldLoopAreRefused`<br>`go:TestQueuesThatOverflowIntoEachOtherStop` |  |
| QUE-37 | Agents in several queues | done | 3 | `go:TestFeatureCodesLogAgentsInAndOut`<br>`go:TestAgentsLogInAndOutAndTakeABreak`<br>`e2e:an agent sees their queues, logs into one and takes a break` |  |
| QUE-38 | Wake-up call menu type | deferred by owner | none |  | The hotel and PMS module is left out for now. |

## IVR, office hours and call flows (IVR)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| IVR-01 | Digital receptionist | planned | 3 | `go:TestAKeySendsTheCallerToTheOptionsDestination`<br>`go:TestIVRMenuTakesAKeyAsRFC4733FromTheOutside`<br>`e2e:lists the seeded menus by number, and axe finds nothing` | IVR menus with a number, greetings per language, keys and office hours (docs/ivr.md); 19 console languages still English. |
| IVR-02 | Key actions | planned | 3 | `go:TestNestedMenusGoDeeperAndBack`<br>`go:TestTheEndCallKeySaysGoodbye`<br>`e2e:a new key goes to the support menu and is saved` | Keys send on, repeat, end the call, go back or choose a language; ring group, queue and voicemail come as destination kinds of their parts. |
| IVR-03 | Direct dial in IVR | planned | 3 | `go:TestDirectDialReachesAnExtensionAndWaitsForMoreDigits`<br>`go:TestIVRMenuLetsAnInternalCallerDialAnExtension` | Direct dialling of extensions, waiting for more digits when a longer number can follow. |
| IVR-04 | Timeout and invalid input | planned | 3 | `go:TestNoKeyRepeatsTheMenuThenTakesTheTimeoutDestination`<br>`go:TestWrongKeysSayInvalidAndEndTheCallAfterTheLastTry` | Timeout and wrong keys with repeat counts and destinations. |
| IVR-05 | Hours destinations | planned | 3 | `go:TestOutsideItsHoursTheMenuSendsTheCallOnWithoutAGreeting`<br>`go:TestABreakAndAHolidayTakeTheirOwnDestinationOrTheClosedOne` | Closed, break and holiday destinations on menus, DIDs and inbound rules. |
| IVR-06 | SMS forward from IVR number | planned | 8 |  |  |
| IVR-07 | Call by name | done | 4 | `go:TestOneNameThatFitsIsCalled`<br>`go:TestSeveralNamesAreReadOut`<br>`go:TestNobodyIsFoundWhoIsHiddenOrInAnotherCompany`<br>`go:TestSpelledDigitsAreNeverDialledAsANumber`<br>`go:TestAnOutsideCallerDialsByName`<br>`e2e:a menu plays it and dials by name` | A key of a menu (docs/ivr.md). |
| IVR-08 | Prompt recording | planned | 3 | `go:TestUploadsAreConvertedToEightKilohertzMono`<br>`e2e:a greeting recording is uploaded, plays and is removed`<br>`go:TestAHolidaysAnnouncementTheMenusPromptSetAndAnMP3Greeting` | WAV and MP3 uploads; recording by phone or browser not yet (#234). |
| IVR-09 | IVR types | planned | 9 |  |  |
| IVR-10 | Department menu | planned | 3 | `go:TestClosedOfficeHoursSendAnOutsideCallerPastTheMenu` | A menu with a greeting and no keys follows office hours to its closed destination. |
| IVR-11 | Office hours | planned | 3 | `go:TestStateFollowsHoursBreaksAndTheTimeZone`<br>`e2e:the week grid takes a break on Saturday and saves it with the holidays` | Schedules with weekly hours, breaks, time zone and department hours (docs/office-hours.md). |
| IVR-12 | Hours applied at destination | planned | 3 | `go:TestOutsideItsHoursTheMenuSendsTheCallOnWithoutAGreeting` | Each DID, rule and menu follows its own schedule. |
| IVR-13 | Holidays | done | 3 | `go:TestHolidaysOfTheScheduleAndOfPublicSetsClose`<br>`go:TestPublicHolidaySetsFollowTheirRules`<br>`e2e:new office hours get a holiday of their own and are deleted again`<br>`go:TestAHolidayPlaysItsAnnouncementFirst`<br>`e2e:a holiday offers it, and it stays while something plays it` | Own holidays (runs, yearly) with an announcement each, and public sets for the German states and six more countries. |
| IVR-14 | Override office hours | planned | 3 | `go:TestFeatureCodesSwitchOfficeHoursForThoseWhoMay`<br>`go:TestAnOverrideHoldsUntilItEnds`<br>`e2e:closing by hand for an hour shows it, and the schedule takes over again` | Open, closed, break or holiday by hand for a while, by API, console and the dial codes of office hours (*51* to *53* by default). |
| IVR-15 | Holiday call script | planned | 9 |  | Not built: a holiday script is a call flow behind office hours today (date and time component plus office hours component); no 3CX-style holiday script type yet. |
| IVR-16 | Visual call flow designer | planned | 9 | `go:TestTheNewDocumentHasNoProblems`<br>`go:TestTheJSONSchemaTakesValidDocuments`<br>`e2e:the keyboard goes from step to step, opens one, and undo takes a change back`<br>`e2e:a step added after another is checked at the step, and removed again`<br>`web:names every node, describes its outputs and problems, and gives one tab stop` | Call flow designer page with an SVG canvas, outline, properties panel, keyboard use, live check, import and export (docs/call-flows.md); drafts with published versions and rollback. |
| IVR-17 | Call flow call components | planned | 9 | `go:TestAMenuKeyFollowsItsPortAndKeepsTheKey`<br>`go:TestInputTakesDigitsUntilTheStopKeyAndChecksThem`<br>`go:TestARecordingRunsAfterThePromptAndCanBePlayedBack`<br>`go:TestATransferByNumberReachesAnExtensionOrAnOutsideNumber`<br>`go:TestCallFlowAsksTheShopAndTransfersTheCaller` | Play, menu, input, record, transfer, disconnect and speech input; speech input needs a speech engine, which is not built (it takes its error output). |
| IVR-18 | Call flow phone system components | done | 9 | `go:TestOfficeHoursTakeThePortOfTheirState`<br>`go:TestMakeCallPlacesACallNowOrAfterTheCaller`<br>`go:TestExtensionStatusGoesIntoAVariable`<br>`go:TestCallFlowChecksTheQueueAndGoesOnByItsAgents`<br>`go:TestAgentLoginLogsTheCallerInAndOut`<br>`go:TestACallFlowLogsTheCallingAgentOutOnAsterisk` | Office hours, make a call, extension status, queue status, and agent login, which logs the calling extension in to a queue or out of it as the agent codes do. |
| IVR-19 | Call flow tool components | planned | 9 | `go:TestAnHTTPRequestFillsVariablesAndKeepsItsSecretOutOfTheTrace`<br>`go:TestRequestsGoThroughTheGuard`<br>`go:TestALookupFindsTheCallerInThePhonebook`<br>`go:TestAMailGoesThroughTheMailerWithinItsLimit` | HTTP requests through the SSRF guard with sealed secrets, phonebook lookup, mail through the mail queue and log; mail attachments and database queries are open. |
| IVR-20 | Call flow logic and variables | planned | 9 | `go:TestConditionsTakeTheFirstTrueBranch`<br>`go:TestSetAndLoopCountRounds`<br>`go:TestEvaluation`<br>`go:TestCanonicalFormParsesToTheSameTree` | Typed variables and a safe expression language with its own parser, fuzzed; conditions, date and time, set and loop components. |
| IVR-21 | Call flow online speech | planned | 10 | `go:TestSpeechGoesThroughTheSpeechSeam`<br>`go:TestSpeechInputWithoutAnEngineTakesTheErrorPort`<br>`go:TestCallFlowsSpeakAndListenThroughTheSpeechSettings`<br>`go:TestSpeechInputThatCannotListenTakesTheErrorPortAtOnce` | Text items and speech input use the engines of Settings › Speech (speech.md): the online service for text to speech, local or online for recognition; a local text-to-speech engine is #603. |
| IVR-22 | Call flow dialers | planned | 9 |  | Not built: make a call places one call now or after the caller; power and predictive dialers are open. |
| IVR-23 | Call flow debugging | planned | 9 | `go:TestATestRunFollowsTheScriptedCaller`<br>`go:TestATestRunUsesTheScriptedHoursAndTime`<br>`e2e:a try follows the scripted caller, says what they hear and marks the path` | Test runs against a simulated phone system with scripted keys, answers, hours and time; trace, path on the canvas, variables and mails it would send. |
| IVR-24 | Call processing scripts | planned | 9 |  | Not built: call flows run as a destination with a number; scripts that run on every call of a trunk or extension are open. |
| IVR-25 | Library of ready-made scripts | planned | 9 | `go:TestReadyMadeFlowsCheckCleanButForWhatThePersonChooses`<br>`e2e:a new flow from the ready-made menu opens in the designer and is deleted` | Ready-made flows: short welcome, menu, order status and messages after hours. |
| IVR-26 | AI call scripts | planned | 10 |  | Needs a realtime voice agent on a media worker (#600). |
| IVR-27 | Route points | planned | 9 |  | Not built: a call flow has a number in the number space, but route points that hold calls for an outside application are open. |
| IVR-28 | Prompt sets | planned | 7 | `go:TestPromptsFromInstalledPacks`<br>`go:TestMediaResolvesInOneLanguageWithCustomRecordingsFirst`<br>`go:TestPromptReachesThePhone` | Sound packs per language (English, German) and prompt sets with recordings are in the API and command line (docs/prompts.md); console page and per-department choice open. |
| IVR-29 | Custom prompts library | done | 3 | `go:TestPromptSetsAndRecordings`<br>`go:TestAnnouncementsArePickedByName`<br>`go:TestAnnouncementsStayInTheirDepartmentAndCompany`<br>`go:TestAnAnnouncementPlaysTheRecordingThatFits`<br>`e2e:one is added with its recording, and gets another language` | Announcements with a name, for queues, menus, call flows and holidays (docs/prompts.md); recording by phone is #234. |
| IVR-30 | Exchange Unified Messaging voice menu | deferred by owner | none |  | Voicemail menus are built without a Microsoft Exchange link. |

## Voicemail (VM)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| VM-01 | Voicemail per user | planned | 4 | `go:TestACallNobodyAnswersEndsInTheBoxAndLightsTheLamp`<br>`go:TestAForwardingRuleSendsTheCallToAnotherBox`<br>`go:TestVoicemailBoxesBelongToTheirPersonAndAdminsSeeTheirDepartments`<br>`go:TestThePINIsAskedAndALockoutFollowsWrongOnes`<br>`e2e:changes the mail and refuses a trivial PIN before it takes a good one` | API, CLI, console, all built (#387); the website docs page is missing |
| VM-02 | Greetings per status | done | 4 | `go:TestARecordedGreetingPlaysInsteadOfTheDefault`<br>`go:TestABusyExtensionPlaysTheBusyGreeting`<br>`go:TestAGreetingAndANewPINByPhone`<br>`go:TestVoicemailGreetingsAndSettings`<br>`e2e:uploads a busy greeting, then deletes it; the default plays again`<br>`e2e:records a greeting with the microphone, listens to it and saves it` | Upload, record in the browser (#425) or by phone, and delete. |
| VM-03 | Email delivery | planned | 4 | `go:TestMailBuildCarriesAnAttachmentAfterTheText` | None, notice, attachment, attachment and delete built (#387) |
| VM-04 | Voicemail in clients | planned | 4 | `go:TestVoicemailBoxesBelongToTheirPersonAndAdminsSeeTheirDepartments`<br>`web:playing a new message marks it heard once`<br>`e2e:a message opens with its player; playing it marks it heard` | Console list, player, mark, forward, call back, delete built (#387); web caller and apps not yet |
| VM-05 | Voicemail menu | done | 4 | `go:TestTheOwnPhoneListensWithoutAPINAndTheLampGoesOut`<br>`go:TestDeleteForwardAndCallBackFromTheMenu`<br>`go:TestACallerLeavesAToneAndTheOwnerHearsItInTheMenu`<br>`go:TestTheMenuChangesTheStatusOfTheOwnPhone`<br>`go:TestTheMenuChangesNoStatusFromElsewhere`<br>`go:TestTheStatusSetInTheVoicemailMenuRulesTheNextCall` | Menu by *97 and from a DID (#387); the status changes from the own phone only (#424, decision P147a). |
| VM-06 | Dial out from voicemail | done | 4 | `go:TestNoCallBackWhileTheSettingIsOff`<br>`go:TestTheMenuCallsANumberOnlyWhenTheBoxAllowsIt`<br>`go:TestNoEmergencyCallAndNoHelpLineFromOutside`<br>`go:TestTheVoicemailMenuDialsOutAsTheExtension`<br>`go:TestDiallingOutIsAnAdministratorsSwitch`<br>`e2e:an administrator lets the menu of a mailbox call out` | Calling a message's caller back, and any number when an administrator allows it for the box (#426); both off by default. |
| VM-07 | Leave message directly | planned | 4 | `go:TestTheCallerSendsListensAndRecordsAgain` | Dial code *4 plus the box's number (#387) |
| VM-08 | Operator from voicemail | planned | 4 | `go:TestTheOperatorKeyLeavesTheGreeting` | * during the greeting goes to the box's operator (#387) |
| VM-09 | Minimum length | planned | 4 | `go:TestAShortMessageIsDiscarded` | Shortest message setting (#387) |
| VM-10 | Quota and cleanup | done | 4 | `go:TestHousekeepingDeletesOldMessagesAndBoxesOfDeletedExtensions`<br>`go:TestAFullBoxSaysSoAndRecordsNothing`<br>`go:TestDeletingAllVoicemailKeepsToTheDepartments`<br>`e2e:deleting all messages asks twice, and the archive needs a backup target` | Quota with a warning mail, retention, box limits (#387), and deleting every message (#426). |
| VM-11 | Remote storage | done | 4 | `go:TestVoicemailIsCopiedToABackupTarget`<br>`go:TestTheVoicemailArchiveNeedsTheRightToSeeBackupTargets` | Messages are copied to a backup target, as recordings are (#423). |
| VM-12 | MWI | planned | 4 | `go:TestACallerLeavesAToneAndTheOwnerHearsItInTheMenu`<br>`go:TestASharedBoxTakesMessagesOnItsNumberAndLightsItsMembers` | Lamps through res_mwi_external (#387) |
| VM-13 | Voicemail transcription | done | 10 | `go:TestAVoicemailTranscriptIsMadeAndMailed`<br>`go:TestTheMailWaitsForTheTranscript`<br>`go:TestVoicemailTranscriptsFollowTheirBox`<br>`web:a failed transcript says why, and asking again says it is being made`<br>`e2e:redirects /supervisor/calls/transcripts, finds a voicemail by what the caller said and shows its transcript and summary; axe finds nothing` | Local whisper.cpp by default or the admin's service; in the console, the API, the command line and the mail (speech.md). The web caller has no voicemail view yet (#604). |
| VM-14 | Shared voicemail | planned | 4 | `go:TestASharedBoxTakesMessagesOnItsNumberAndLightsItsMembers`<br>`go:TestASharedVoicemailBoxHasANumberAndMembers` | Shared boxes with a number and members built (#387) |
| VM-15 | Self-identification name | planned | 4 |  | The name greeting is recorded and played (#387); call by name does not use it yet |

## Fax (FAX)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| FAX-01 | Fax server | planned | 4 | `go:TestAFaxFromOutsideArrivesIntactOverT38`<br>`go:TestAFaxToOutsideArrivesIntactOverT38`<br>`go:TestAReceivedFaxBecomesAPDFAndGoesOutByMail`<br>`go:TestASubmittedFaxIsQueuedSentAndReported`<br>`e2e:a fax to another box of the server arrives there with its cover page` | Built: receive and send over T.38 and G.711 with ECM, PDF in the console and by mail, queue with retries, cover page (docs/fax.md) |
| FAX-02 | Fax extension 888 | planned | 4 | `go:TestBoxesKeepTheirNumberAndWhoReadsThem`<br>`go:TestAFaxToAnInternalBoxArrivesAtOnce`<br>`go:TestAFaxDIDReceivesThroughTheHelper` | Built: fax boxes take an internal number (888 in the seed); DIDs, inbound rules and trunks point at them as destination kind fax |
| FAX-03 | G.711 to T.38 fallback | planned | 4 | `go:TestAFaxFromOutsideArrivesIntactAsAudio`<br>`go:TestAFaxToOutsideArrivesIntactAsAudio`<br>`go:TestFaxDetectionTakesAFaxOnAVoiceNumber`<br>`go:TestLineDetectionTakesAFaxSentToDigitsOnly`<br>`e2e:a number takes faxes with one switch, into the box the server picks`<br>`e2e:a line's calls for numbers not entered take faxes with one switch` | Built: T.38 with fallback to audio both ways, and fax detection (CNG) per DID and per line for calls that match no DID |
| FAX-04 | Fax retention | done | 4 | `go:TestRetentionDeletesOldFaxesWithTheirFiles`<br>`go:TestFaxesAreCopiedToABackupTarget`<br>`go:TestTheFaxArchiveNeedsTheRightToSeeBackupTargets`<br>`go:TestTheRetentionAndTheCopiesOfFaxes`<br>`e2e:the settings show what admins change and keep the rest under Advanced`<br>`e2e:faxes are archived to a backup target` | Retention days in Settings › Fax (default 365, 0 keeps faxes), cleaned up hourly; faxes are copied to a backup target, as voicemail is (#440). |
| FAX-05 | Fax machines on ATA | done | 4 | `go:TestThePartTurnsOnT38ForAdapters`<br>`go:TestAFaxFromAnAdaptersMachineArrivesInABoxOverT38`<br>`go:TestAFaxFromAnAdaptersMachineReachesAnOutsideMachineOverT38`<br>`go:TestAFaxFromOutsideReachesAnAdaptersMachineOverT38`<br>`go:TestAFaxFromAnAdapterWithoutT38ArrivesInABoxAsAudio` | T.38 on the endpoints of analogue adapters; the call tests send pages through an adapter in T.38 gateway mode both ways (#441). |
| FAX-06 | Fax list | planned | 4 | `go:TestFaxBoxesFaxesAndTheirRules`<br>`web:a fax call keeps only End`<br>`e2e:lists the faxes of the boxes in reach with the shared list, and axe finds nothing`<br>`e2e:sees the faxes of the boxes they read and cannot change boxes` | Built: received and sent lists per box and department with PDF link, filters, retry, cancel and delete |

## Clients and apps (CLI)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| CLI-01 | Web caller | planned | 2 | `e2e:the browser calls a phone and both hear each other`<br>`e2e:a phone calls the browser and both hear each other`<br>`go:TestTheSIPSocketFollowsTheSession`<br>`e2e:two tabs: only one registers and rings, the other takes over when it closes`<br>`go:TestWebCredentialsExpireAndAreRenewed`<br>`e2e:the dial pad: keys type the number, matches appear, the last number waits as redial`<br>`e2e:the app calls a phone from the dial pad; mute, hold and Hang up work from the call screen` | The web caller app at /phone: dial pad, call screen, history, contacts, favourites and settings on the softphone core (docs/web-caller.md). |
| CLI-02 | Install the web caller as an app | planned | 2 | `e2e:settings: audio, ring tone, status and push; the app installs and opens on the dial pad`<br>`go:TestTheServiceWorkerAndManifestAreRevalidatedEveryTime` | Installable with a manifest, the NeoPBX app icons and a service worker that caches the shell only (docs/web-push.md). |
| CLI-03 | Login | planned | 2 |  |  |
| CLI-04 | Team view | planned | 2 | `e2e:the team: search, favourites only, a person with the favourite switch` | Contacts, Colleagues: the extensions one sees with lamps from the live presence, Call or Pick up. |
| CLI-05 | Dialer | done | 2 | `web:digits as people type them find phonebook numbers and extensions`<br>`e2e:a pasted number loses its formatting`<br>`web:from the desk phone the server rings it first; an emergency call still goes out here`<br>`go:TestACallShowsOnlyANumberFromThePersonsList`<br>`go:TestTheDialPadLearnsWhichNumberACallWillShow`<br>`e2e:the dial pad shows the number an outbound rule sets, in place of the choice (#402)` | Search over colleagues and both phonebooks, Call from, Number shown, and the number a rule sets (docs/web-caller.md). |
| CLI-06 | In-call actions | planned | 2 | `e2e:the browser holds and resumes, and so does the phone`<br>`e2e:keys go both ways: RFC 4733 from the browser, tones from the phone`<br>`e2e:mute sends silence`<br>`web:a blind transfer refers the call and ends it as transferred`<br>`web:in a call: who, the number, the timer, the controls and Hang up`<br>`e2e:Transfer now from the call screen hands the phone to another one`<br>`e2e:a call that rings during another one is answered and the first waits on hold` | Call screen: mute, hold, keypad, transfers, add call and switch, merge through the engine; attended transfer #403, record on demand #399, video #396; Move this call to another device of the person or the mobile, and Take it here for a call on another device (docs/own-devices.md). |
| CLI-07 | Pop-out dialer | done | 2 | `e2e:the pop-out phone opens from More, dials through the main window and shows the call (#402)` | Dial pad and call in a Document Picture-in-Picture window (docs/web-caller.md). |
| CLI-08 | BLF panel | planned | 2 | `e2e:three columns: the dial pad, the recent calls, the favourites; letters search the matches` | Favourites are the web device's BLF keys with lamps; Pick up while a call rings there. |
| CLI-09 | Call history | planned | 2 | `e2e:recent calls with a filter; a call opens in place and Back returns`<br>`web:incoming, outgoing and missed, with call back` | History of one's own extension from the journal, all or missed, with call back; transcription snippets come with phase 10. |
| CLI-10 | Contacts view | planned | 2 | `e2e:the phonebook: add a contact, find it, delete it`<br>`go:TestPhonebookRoutesKeepPersonalBooksPrivateAndCompanyBooksToTheirPermissions` | Contacts with the personal and company phonebooks: add, edit, delete, CSV and vCard import and export (docs/phonebook.md). |
| CLI-11 | Recordings view | done | 4 | `flutter:a recording plays in the list; Delete shows where the server allows it`<br>`flutter:a recording the server keeps stays in the list with its reason, one it deletes goes`<br>`e2e:redirects /supervisor/calls/recordings to recorded calls and lists the seeded recordings; axe finds nothing`<br>`e2e:opens a stereo recording on Call detail with its player, speed toggle, paused span and download` | The console page Recordings lists, plays and downloads a person's own recordings; the web caller shows them with each call, the apps list them under Recent (docs/mobile.md). |
| CLI-12 | Settings: forwarding | planned | 2 |  | The web caller's bar sets one's status and links to the forwarding rules (/status). |
| CLI-13 | Settings: greetings, BLF, call link, chat, audio and video | planned | 2 |  | Settings: microphone with level meter, speaker and ringing device with test tones, ring tones; greetings and chat settings come with their parts. |
| CLI-14 | Notifications | planned | 2 | `go:TestARingingCallIsPushedOnceWithoutTheCallerUnlessTheSettingSaysSo`<br>`web:a call push names no caller unless the server sent one, and opens the call` | Incoming calls as browser notifications in a hidden tab, and Web Push when no tab is open (docs/web-push.md). |
| CLI-15 | Banner and branding | planned | 2 |  |  |
| CLI-16 | Interaction history | planned | 8 |  |  |
| CLI-17 | Click to call browser extension | planned | 12 | `e2e:pairs with the server through the code the person approves`<br>`e2e:turns numbers on a page into links, and a click calls from the extension`<br>`e2e:the popup shows the account and the last calls, and calls a typed number`<br>`e2e:unpairing ends the token on the server`<br>`go:TestClickToCallPairingGivesATokenThatOnlyCalls`<br>`go:TestClickToCallTokenPlacesACallFromItsOwnExtension`<br>`web:international numbers with a plus`<br>`e2e:pairs a browser with the code it shows, and the extension gets a token that places calls` | Browser extension for Chromium and Firefox (apps/browser-extension, docs/apps.md): links on pages, Call the selected number, popup with last calls, pairing with a calling-only token; store publishing open (#526). |
| CLI-18 | Desktop app | planned | 12 | `e2e:the first start checks the address and opens the server’s web caller`<br>`e2e:the incoming call window answers through the bridge`<br>`e2e:the server gets the microphone and camera while other permissions are denied`<br>`e2e:other sites open in the browser, never in the app`<br>`e2e:the mini window stays on top at the corner of the screen and opens where it was moved to`<br>`e2e:adds two phone systems with isolated partitions and switches without reloading`<br>`e2e:places a real call through Asterisk between two desktop apps with two-way audio, mute and hangup`<br>`web:dials at once for the shortcut and fills the field for a phone link` | Electron app around the web caller (apps/desktop, docs/apps.md): multiple phone systems in isolated partitions, mini window, tray with status and redial, badges, native notifications, tel:/callto:/sip: confirmation, HID and screen pickers, offline backoff, redacted diagnostics, AppImage/deb/rpm/NSIS/dmg (arm64+x64); signed installers and updates open (#525). |
| CLI-19 | Desktop app hot keys and themes | planned | 12 | `web:needs a modifier and one key` | Desktop app: configurable global shortcuts for dial selection, answer and hang up with conflict reporting; the theme follows the system and the web caller. |
| CLI-20 | Desktop app opens a page with the caller's number | planned | 12 | `web:is a web address that holds {number} once`<br>`web:waits until the call is answered when configured for answered` | Desktop app: a web address with {number} opens in the browser when a call rings or once it is answered (#528). |
| CLI-21 | Desktop app deployment | done | 12 | `e2e:a tel: link puts its number on the dial pad`<br>`flutter:the preset server: the file's, else --server=, and which of them`<br>`flutter:Windows: the MSI's server is the administrator's, after the file's and before --server=` | Desktop app: --server, --hidden and --profile on the command line, a policy file and a Windows MSI with SERVER= (docs/mobile.md); the Flutter test apps/mobile/test/features/desktop/policy_test.dart covers the policy file and the MSI's server. |
| CLI-22 | Desktop app setup through single sign-on | planned | 12 | `web:lets a sign-in through an identity provider leave the server for a while` | Desktop app: the person signs in in the window, also through an identity provider; the server's address is typed once. |
| CLI-23 | Set up the phone apps from the desktop app | done | 12 | `e2e:sets up the phone app by QR code, supports hide and replace, and clears on redeem` | The desktop app uses the web caller setup section (#530, #397). |
| CLI-24 | iOS app | planned | 12 |  |  |
| CLI-25 | Android app | planned | 12 |  |  |
| CLI-26 | QR and file provisioning | done | 2 | `go:TestAppEnrolmentAndSIPDevice` | One-time app enrolment by QR code, link and file (#397). |
| CLI-27 | Push notifications | planned | 12 | `go:TestMobilePushThroughConsoleRelayAndProviders`<br>`go:TestMobilePushNotifierDiscardsOnlyGoneTokensAndReportsErrors`<br>`e2e:mobile push saves through the section Save bar and delivery is visible at the phone engine` | The server and relay deliver calls, chat and voicemail through local push service fakes. Phone app integration is in the mobile-push workstream. |
| CLI-28 | Tunnel in apps | planned | 14 |  |  |
| CLI-29 | Apple Watch | planned | 12 |  |  |
| CLI-30 | Android Auto and CarPlay | planned | 12 |  |  |
| CLI-31 | Live translation on iOS | planned | 12 |  |  |
| CLI-32 | AI call screening in apps | planned | 12 |  |  |
| CLI-33 | Change password in apps | planned | 12 |  |  |
| CLI-34 | Block spam from apps | planned | 12 |  |  |
| CLI-35 | Calling from Microsoft Teams | deferred by owner | none |  | Generic SIP trunks over TLS are built instead. |
| CLI-36 | TAPI driver | deferred by owner | none |  | The call control API and webhooks are built instead. |
| CLI-37 | Override office hours in clients | planned | 3 |  |  |
| CLI-38 | Accessibility | planned | 2 |  | Lamps and states say their meaning in words next to the mark; every call control has a name and keyboard use. |

## Chat and messaging (CHAT)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| CHAT-01 | Internal chat | planned | 8 | `go:TestTeamConversationsArePrivateToTheirMembers`<br>`go:TestGroupRolesDecideWhoManagesTheGroup`<br>`go:TestChatRoutesThroughThePipeline`<br>`web:Enter sends the text and empties the field; Shift+Enter does not send`<br>`e2e:two people chat through the server and see each other type and write` | Direct, group and department conversations with roles, replies, mentions, edits, read marks and search; docs/chat.md. Texts English outside de until translated. |
| CHAT-02 | Unified inbox | planned | 8 | `go:TestAnSMSWaitsForTheRingGroupAndTheFirstAnswerTakesIt`<br>`go:TestAWebVisitorWaitsForTheWidgetsDestinationAndAnswersGoBackToTheWidget`<br>`e2e:an SMS comes in live, Ben takes it and answers through the provider`<br>`e2e:a visitor and an agent in the web caller chat both ways, and the agent’s close ends the visitor’s chat` | Team, SMS and website visitors' conversations (channel web) share one list with filters; WhatsApp, Facebook and RCS are deferred. |
| CHAT-03 | Routing to queue or user | planned | 8 | `go:TestAnSMSBelongsToTheDepartmentThatAnswersIt`<br>`go:TestAnSMSFollowsTheNumbersOfficeHours`<br>`go:TestAWaitingSMSIsNotMovedWhenTheHoursChange`<br>`go:TestAnSMSOutsideTheHoursGetsTheAutoReply`<br>`go:TestOneAutoReplyPerClosedStretch` | SMS numbers route to an extension, ring group or queue, and outside their office hours to a closed destination, with an optional auto reply once per closed stretch (docs/chat.md). |
| CHAT-04 | Take ownership | planned | 8 | `go:TestAReaderWhoLostAConversationIsToldItIsGone` | The first answer or Take gives an agent the conversation; the others lose it at once. |
| CHAT-05 | Chat transfer | planned | 8 |  | Hand on to an agent or back to a destination (POST .../transfer, Hand on in the console). |
| CHAT-06 | Dealt with and archive | planned | 8 | `go:TestCloseIdleClosesOnlyQuietExternalConversations` | Close, reopen, delete; the next message of the person opens a new conversation; transcript by mail. |
| CHAT-07 | Quick reply templates | planned | 8 | `go:TestQuickRepliesFollowChatEditInTheirDepartment` | By category and language, per department or for all; picked in the composer. |
| CHAT-08 | Unknown contact handling | planned | 8 |  | Contacts are named through the API and opt-outs lifted under Chat settings; adding to the phonebook from the chat is open. |
| CHAT-09 | Files and images | planned | 8 | `go:TestTypeOfTakesOnlyFilesWhoseContentMatchesTheirName`<br>`go:TestUploadsAreCheckedKeptAndOnlyTheirReadersOpenThem`<br>`go:TestClamdSpeaksINSTREAM` | PDF, Office, OpenDocument, text, CSV and pictures checked by content, with an optional clamd. |
| CHAT-10 | Block and end session | planned | 8 | `go:TestLiveChatBlocksAreScopedPerDepartment`<br>`go:TestLiveChatBlocksMultiCompanyIsolation` | Web chat: agents end a visitor's chat (Mark dealt with in the chat, or End chat on the Live chat page) and block or lift addresses per department for that department's widgets only (docs/live-chat.md); blocking from the chat page itself is not built. |
| CHAT-11 | Website chat widget | planned | 8 | `go:TestLiveChatVisitorsChatWithTheAgentsInTheTeamChat`<br>`go:TestLiveChatWithNobodyToAnswerOffersTheOfflineForm`<br>`e2e:a visitor and an agent in the web caller chat both ways, and the agent’s close ends the visitor’s chat` | Widget, public routes, offline form, pre-chat fields, chats with the agents in the team chat (channel web) and the browser call to one destination are built (docs/live-chat.md); the call through a real Asterisk has no test yet (#615). |
| CHAT-12 | Widget styling | planned | 8 |  | Colour, side, bubble or bar, theme and phones on or off per widget; no custom icon, font or animation. |
| CHAT-13 | Widget texts | planned | 8 |  | Own texts per language, the visitor's browser language, greetings, privacy notice and the offline form; widget texts in all 26 languages. |
| CHAT-14 | Widget agent display | planned | 8 |  | The agent's own name or one name per widget; no avatar. |
| CHAT-15 | Call queue when no chat agent | planned | 8 | `go:TestLiveChatAWidgetOffersACallAfterItsSeconds`<br>`go:TestASupervisorNoticeGoesOutOnceAfterTheMinutes`<br>`go:TestTheSupervisorNoticeGoesToTheSupervisorsOfTheDestination` | A widget offers the visitor a call after its seconds (docs/live-chat.md); an SMS number mails the supervisors when a conversation waits its minutes with nobody taking it (docs/chat.md). |
| CHAT-16 | WordPress plugin and embed code | planned | 8 |  | The embed tag with copy in the console; the WordPress plugin is described in docs/live-chat.md and not built. |
| CHAT-17 | WhatsApp messaging | deferred by owner | none |  | The message channel interface is built so this becomes an adapter later. |
| CHAT-18 | Facebook Messenger | deferred by owner | none |  | The message channel interface is built so this becomes an adapter later. |
| CHAT-19 | SMS/MMS | planned | 8 | `go:TestSevenSendsTheFormAndReadsTheMessageID`<br>`go:TestSevenWebhooksAreSignedFreshAndOnce`<br>`go:TestStopEndsTheMessagesToAContactUntilStart`<br>`go:TestChatRoutesThroughThePipeline` | Two-way SMS through seven.io (untested with an account) or the test provider; STOP and START; MMS is open. |
| CHAT-20 | Chat retention | planned | 8 | `go:TestTheArchiveWritesYesterdaysConversationsWithPeopleOutside`<br>`go:TestMissedDaysAreCaughtUpOldestFirstAndAFailedDayIsTriedAgain`<br>`go:TestTheArchiveIsEncryptedWithTheBackupPassphrase`<br>`go:TestRetentionWaitsForTheArchive`<br>`go:TestChatArchiveBehindIsOnAdminHome` | Retention by days and closing quiet conversations; a daily archive with files to a backup target, encrypted like the backups (docs/chat.md); retention waits for the archive, and Admin home says when it falls behind (#519). |
| CHAT-21 | Chat notifications | planned | 8 | `go:TestNotificationsGoToReadersWithoutATabUnlessTheyMuted`<br>`go:TestAChatMessageIsPushedWithItsConversationAndNoText`<br>`go:TestDigestsMailUnreadMessagesOnceAfterTheWait`<br>`web:a message of another conversation counts as unread and tells the reader` | Toast, sound and browser notification in the app, Web Push without a tab, mail digests. |
| CHAT-22 | RCS channel | deferred by owner | none |  | The message channel interface is built so this becomes an adapter later. |

## Video meetings (MEET)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| MEET-01 | Quick meeting | planned | 11 | `go:TestMeetingLinksAndNumbersAreUnguessableAndUnique`<br>`e2e:makes a scheduled meeting with invitees and mails them the invitation` | Start now, link and mail built; WhatsApp share and QR code open (#508). |
| MEET-02 | Scheduled meetings | done | 11 | `go:TestScheduledMeetingsNeedTimesAndValidInvitees`<br>`go:TestInvitationsFoldLinesAndEscapeText`<br>`go:TestMeetingsThroughTheAPIFromCreationToTheLobby`<br>`e2e:makes a scheduled meeting with invitees and mails them the invitation`<br>`web:sends times in UTC, the kind only on creation and no title for a personal room` | Meeting and webinar profiles, invitations by mail with an .ics file; the named calendars are deferred with Microsoft 365 and Google. |
| MEET-03 | Browser join | done | 11 | `go:TestGuestsNeedThePasscodeAndTooManyWrongOnesStopThem`<br>`go:TestMeetingsThroughTheAPIFromCreationToTheLobby`<br>`e2e:two browsers: the guest waits in the lobby, then both see and hear each other` |  |
| MEET-04 | Personal meeting link | planned | 11 | `go:TestPersonalRoomIsMadeOnceAndCannotBeDeleted`<br>`e2e:sees no meetings of others and no settings, and sets up a personal room` | Personal room built; the notice to its owner when someone knocks is open (#508). |
| MEET-05 | Approve participants and lock | done | 11 | `go:TestTheLobbyHoldsGuestsUntilAnOrganiserAdmitsOrDeniesThem`<br>`go:TestALockedMeetingTakesOnlyItsOrganisers`<br>`go:TestRemovedParticipantsAreDroppedAndKeptOutOfTheRoom`<br>`e2e:the organiser removes a guest, who is dropped and told why`<br>`web:waits in the lobby and enters the room once admitted, with the media chosen` |  |
| MEET-06 | Roles | planned | 11 | `go:TestTokensCarryTheRightsOfRoleAndProfile`<br>`go:TestPromotionGivesFullRightsAndAttributes`<br>`go:TestMuteStopsOnlyTheNamedSource` | Organiser, co-organiser and participant with mute, stop camera and remove built; presenter, spotlight and camera request open (#508). |
| MEET-07 | Meeting profiles | planned | 11 | `go:TestTokensCarryTheRightsOfRoleAndProfile`<br>`web:keeps a webinar participant from the sources the meeting does not allow` | Meeting and webinar profiles with rights and start when the organiser joins built; hiding names open (#508). |
| MEET-08 | Screen sharing | planned | 11 |  | Screen sharing with tab audio is built on the meeting page; a browser test of it is open (#508). |
| MEET-09 | Remote control | planned | 11 |  |  |
| MEET-10 | Whiteboard | planned | 11 |  |  |
| MEET-11 | PDF and image sharing | planned | 11 |  |  |
| MEET-12 | Chat and file sharing | planned | 11 | `go:TestChatNeedsAdmissionAndTheRight`<br>`e2e:the chat and a raised hand reach the others` | Chat built; files in the chat open (#508). |
| MEET-13 | Q&A | planned | 11 |  |  |
| MEET-14 | Polls | planned | 11 |  |  |
| MEET-15 | Live streaming to YouTube | planned | 11 |  |  |
| MEET-16 | Play a YouTube video in a meeting | planned | 11 |  |  |
| MEET-17 | Raise hand | done | 11 | `e2e:the chat and a raised hand reach the others` |  |
| MEET-18 | Layouts | planned | 11 | `web:put a shared screen first, then oneself in the grid, then the others by name`<br>`web:show who spoke last large in the speaker layout` | Grid and speaker layouts built; full screen open (#508). |
| MEET-19 | Media settings | planned | 11 |  |  |
| MEET-20 | Self test and statistics | planned | 11 |  |  |
| MEET-21 | Meeting recording | planned | 11 | `go:TestRecordingStartsOnlyInALiveMeetingAndFollowsTheEgress` | Recording through LiveKit Egress built; the recording part's storage and a real Egress test open (#507). |
| MEET-22 | Participant limits | planned | 11 |  | No edition gates; the most people in one meeting is a setting (meetings.max_participants). |
| MEET-23 | Media server for meetings | done | 11 | `go:TestConfigsKeepTheSFUOnTheLoopbackAndWriteOnlyWhatIsOn`<br>`go:TestKeysAreMadeOnceAndSealed`<br>`go:TestTheSFUSocketPassesSignallingToLiveKit`<br>`e2e:three browsers: everybody hears each of the others on their own track` | LiveKit next to the server, configured and keyed by NeoPBX, its state on the meetings page. |
| MEET-24 | Web call link | planned | 11 |  |  |

## Integrations (INT)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| INT-01 | Microsoft 365 user sync | deferred by owner | none |  | LDAP sync is built instead. |
| INT-02 | Microsoft 365 sign-in | deferred by owner | none |  | Sign-in through any OIDC provider is built instead. |
| INT-03 | Microsoft 365 contacts | deferred by owner | none |  | Generic lookup providers are built instead. |
| INT-04 | Teams presence sync | deferred by owner | none |  | Status webhooks and the API are built instead. |
| INT-05 | Microsoft 365 calendar presence | deferred by owner | none |  | Status can be set through the API instead. |
| INT-06 | Mail through Microsoft 365 or Google | deferred by owner | none |  | Mail goes through any SMTP server instead. |
| INT-07 | Google Workspace user sync | deferred by owner | none |  | LDAP sync is built instead. |
| INT-08 | Google sign-in | deferred by owner | none |  | Sign-in through any OIDC provider is built instead. |
| INT-09 | Google calendar presence | deferred by owner | none |  | Status can be set through the API instead. |
| INT-10 | Google storage and speech | deferred by owner | none |  | S3-compatible storage and OpenAI-compatible speech endpoints are built instead. |
| INT-11 | reCAPTCHA on sign-in | planned | 7 |  |  |
| INT-12 | Named CRM integrations | deferred by owner | none |  | Generic lookup providers with templates are built instead. |
| INT-13 | CRM lookup and screen pop | done | 13 | `go:TestALateCallerNameReachesTheRingingPhones`<br>`go:TestACallerNameThatNeverComesLeavesTheCallAlone`<br>`go:TestASlowProviderNeverHoldsUpTheAnswer`<br>`go:TestTheNeoDeskTemplateFindsAPersonWithDevices`<br>`go:TestLookupProvidersNeedTheIntegrationPermissionAndAStepUp`<br>`web:shows the computers of a NeoDesk contact during the call`<br>`e2e:can name the other party of an own recent call`<br>`e2e:can search NeoDesk for contacts and their devices`<br>`e2e:a test with a number finds a NeoDesk person and links their computers` | Lookup providers name callers on the phones, in the call log and in the web caller, with a link to the contact and NeoDesk computers (docs/lookup.md). |
| INT-14 | CRM search | planned | 13 | `go:TestANewContactIsMadeAtTheProviderAndFoundAfterwards` | GET /api/lookup/search and neopbx lookup search are built (docs/lookup.md); the web caller's contacts page does not search providers yet. |
| INT-15 | CRM contact creation | planned | 13 | `go:TestANewContactIsMadeAtTheProviderAndFoundAfterwards` | POST /api/lookup/providers/{id}/contacts and neopbx lookup create-contact are built (docs/lookup.md); no console button yet. |
| INT-16 | Call and chat journaling | planned | 13 | `go:TestEndedCallsAreLoggedAtTheProvider` | Calls are logged at providers with retries (docs/lookup.md); chat transcripts, summaries and sentiment come with chat and transcription. |
| INT-17 | CRM template engine | planned | 13 | `go:TestPathsPickValuesFromJSON`<br>`go:TestPathsPickValuesFromXML`<br>`go:TestTemplatesEscapeValuesForWhereTheyStand`<br>`go:TestMappingsAreChecked`<br>`web:adds NeoDesk from its template with the token`<br>`e2e:adds a provider from the generic template after a step-up, moves it, switches it off and deletes it` | Templates as data with JSON and XML answers, API key, bearer and basic sign-in (docs/lookup.md); OAuth 2 sign-in is open. |
| INT-18 | CRM contact caching | planned | 13 | `go:TestAnswersAreCachedForTheProvidersTime` | Answers are cached in memory per provider for a short time (docs/lookup.md); keeping matched contacts in the company phonebook is open. |
| INT-19 | Data connectors | planned | 13 |  |  |
| INT-20 | Grafana and Power BI dashboards | planned | 13 |  |  |
| INT-21 | Hotel module | deferred by owner | none |  | The hotel and PMS module is left out for now. |
| INT-22 | PMS protocols | deferred by owner | none |  | The hotel and PMS module is left out for now. |
| INT-23 | Amazon S3 storage | planned | 7 |  |  |
| INT-24 | Outgoing webhooks | planned | 9 | `go:TestADeliveryIsSignedAndLogged`<br>`go:TestFailedDeliveriesAreRetriedWithBackoff`<br>`go:TestAWebhookIsPausedAfterRepeatedFailures`<br>`go:TestWebhookRoutes`<br>`web:a webhook says whether it runs, why the server paused it, or that it is off` | Webhooks with department scope, signed deliveries, retries, a delivery log and pausing (docs/webhooks.md); voicemail, fax and recording events come with their parts. |

## Reporting and logs (REP)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| REP-01 | Call log | planned | 6 | `go:TestJournalWritesInBatchesAndKeepsTheNewestVersion`<br>`go:TestTheJournalFiltersByDepartmentAndHowACallEnded`<br>`go:TestTheSampleWeekHasEveryKindOfCallWithItsLegs`<br>`web:puts the ringing and the talk on one scale from the start`<br>`e2e:the call log filters by chips, advanced filters and search, and opens a call detail page` | The call log page with filters, call details and the timeline of legs and segments, and its CSV export are built (calls.md); each web or app leg shows the quality its device measured (call-quality.md); recordings, transcripts, summaries and cost come with their parts. |
| REP-02 | Inbound calls | planned | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`go:TestInboundCallsAreCountedAndFilteredByTheirRule`<br>`go:TestCallReportsFilterByTheTagOfACallFlow`<br>`e2e:inbound calls are grouped and filtered by the rule they took` | Inbound calls by number, by the inbound rule they took and by trunk and direction are reports, with a filter by call flow tag (docs/reports.md); AI summaries come with the AI part. |
| REP-03 | Outbound calls | planned | 6 | `go:TestReportsMatchTheScriptedMorning` | Outbound calls by rule and calls by trunk, answered and not, are reports (docs/reports.md); costs wait for call prices (REP-27). |
| REP-04 | Chat log | planned | 8 |  |  |
| REP-05 | Audit log | done | 6 | `go:TestReportsOverCallbacksMenusAndTheAuditLogCountWhatWasWritten`<br>`go:TestReportsNeedThePermissionAndCheckTheirParameters` | The audit log is a report with the action and department filters, for holders of audit.view, next to the audit page. |
| REP-06 | Inbound rules report | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`go:TestReportsReadOnlyTheDepartmentsOfTheReader` | The report "Where numbers go" lists each number with its trunk, department, destination and inbound rules. |
| REP-07 | Abandoned queue calls | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`go:TestEveryReportAnswersInASecondOverAMillionCalls` | Abandoned queue calls with the wait and the agents polled. |
| REP-08 | Answered by waiting time | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Answered queue calls in wait bands; sentiment comes with the AI part. |
| REP-09 | Queue callbacks | done | 6 | `go:TestReportsOverCallbacksMenusAndTheAuditLogCountWhatWasWritten` | Callbacks booked, placed, answered, failed and not taken per queue. |
| REP-10 | Queue failed callbacks | done | 6 | `go:TestReportsOverCallbacksMenusAndTheAuditLogCountWhatWasWritten` | Each callback an agent placed that nobody answered. |
| REP-11 | SLA statistics | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`e2e:a report shows its rows with the totals and follows its period and filters` | Calls in and out of the SLA per queue, with the SLA time and the short abandons left out as filters. |
| REP-12 | SLA breaches | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Each queue call that waited longer than the SLA. |
| REP-13 | Queue performance overview | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`e2e:a report shows its rows with the totals and follows its period and filters`<br>`e2e:the export downloads the report as a CSV file with the column names` | Received, handled and not handled per queue and per agent (Agents in queues). |
| REP-14 | Detailed queue statistics | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Answered, abandoned, serviced percent, talk and wait times and callbacks per queue. |
| REP-15 | Team queue statistics | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Each queue with its agent count, agents logged in and calls. |
| REP-16 | Agent in queue statistics | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`go:TestTheQueueSaysAnAgentIsFreeOnceTheCallIsOver` | Per agent and queue: offered, answered, talk time, and the time per state from the recorded agent states. |
| REP-17 | Agent login history | done | 6 | `go:TestReportsOverCallbacksMenusAndTheAuditLogCountWhatWasWritten` | Queue logins, logouts and breaks from the audit log, with who did it and why. |
| REP-18 | Extension statistics | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`e2e:sees the extensions of her department only` | Calls, answered and talk time per extension; sentiment comes with the AI part. |
| REP-19 | Extensions by ring group | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Ring group calls per member: rung, answered and ring times. |
| REP-20 | Ring group report | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Received, answered, abandoned, talk and ring times per ring group. |
| REP-21 | User activity | done | 6 | `go:TestReportsMatchTheScriptedMorning` | Answered and unanswered calls per extension and day. |
| REP-22 | Call distribution | done | 6 | `go:TestReportsMatchTheScriptedMorning`<br>`e2e:a report of calls by hour has every hour of the day` | Inbound, outbound and internal calls per hour, weekday, day, week or month in the reader's time zone. |
| REP-23 | Call cost by extension/department | planned | 6 | `go:TestReportsMatchTheScriptedMorning` | Call minutes by destination class are a report; prices from a rate table are missing (REP-27). |
| REP-24 | Chat reports | planned | 8 |  |  |
| REP-25 | Scheduled reports | done | 6 | `go:TestSchedulesRunAtTheirHourAndCoverThePeriodBefore`<br>`go:TestDueSchedulesRunOnceAndMoveOn`<br>`go:TestAScheduledReportIsMailedInTheRecipientsLanguageWithTheFile`<br>`go:TestScheduledReportsStayInTheirDepartmentAndKeepARunHistory`<br>`e2e:a scheduled report shows its runs, goes out now and is made and deleted`<br>`go:TestHourlySchedulesAreHeldShorter`<br>`e2e:a report goes out every hour, without an hour to pick` | Any report hourly, daily, weekly or monthly as CSV or PDF with a link, in each recipient's language and time zone, with a run history; an hour without calls sends no mail. |
| REP-26 | Export | done | 6 | `go:TestTheExportHoldsWhatTheListShowsAndIsAudited`<br>`e2e:the export writes the filtered calls into a CSV file and says how many`<br>`go:TestReportExportsAreFilesInTheReadersLanguageAndAudited`<br>`e2e:the export downloads the report as a CSV file with the column names`<br>`go:TestTableRepeatsItsHeadersOnEveryPage` | Every report exports as CSV or PDF (GET /api/reports/{id}/export, neopbx reports export), audited; the call log has its CSV export. |
| REP-27 | Call cost rates | planned | 6 |  | Not built; the reports count started minutes in the meantime. |
| REP-28 | Call record output | planned | 6 | `go:TestARecordNeverHoldsTheNumberOfAHelpLine`<br>`go:TestEachEndedCallGoesOutOnceInTheChosenFields`<br>`go:TestFilesStayInTheirFolder`<br>`go:TestADeadTargetLosesNoCall`<br>`go:TestASocketIsEncryptedAndCheckedByDefault`<br>`go:TestTheCallRecordOutputIsTheServerAdministratorsAndAudited`<br>`e2e:is set up, tested and saved after the password is confirmed` | One file, a file per call and a TCP address the server connects to, with chosen fields in CSV or JSON lines, are built (docs/call-records.md); a port that programs connect to is not (#536). |
| REP-29 | Event log | done | 6 | `go:TestSystemNotificationsMailEachTopicOncePerInterval`<br>`go:TestTheWatcherWritesLinkAndTrunkChangesOnce`<br>`go:TestTheWatcherWritesTheStartAndTheStop`<br>`go:TestTheEventLogIsForSystemRolesAndItsPurgeNeedsAStepUp`<br>`e2e:the event log filters by level and source and searches the values` | The event log with levels, codes, filters, CSV download, purge, retention and mail alerts on events are built (docs/reports.md, docs/system.md). |
| REP-30 | Activity log | planned | 6 |  | Not built; the call log's timeline shows a call's legs and segments. |
| REP-31 | Recordings management | planned | 6 | `go:TestRecordingsAreSeenByTheirPartiesAndTheirDepartment`<br>`e2e:filters recorded calls by direction and searches by number, kept in the address`<br>`e2e:deletes the failed recording from Call detail after asking`<br>`go:TestSeveralRecordingsAreDeletedAndDownloadedByTheirDepartments`<br>`e2e:several recordings go into one ZIP file and are deleted together after asking` | List with filters, ranged play, download and delete of one or several, each audited, are built; archiving a selection and transcribing on demand from the list are missing. |

## AI features (AI)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| AI-01 | AI providers | planned | 10 |  | Any OpenAI-compatible endpoint with the admin's sealed key for transcripts, summaries and speech, or the local whisper.cpp engine (speech.md); realtime agents are #600. |
| AI-02 | AI Receptionist | planned | 10 |  | Realtime voice agent: needs a media worker on ARI External Media (#600). |
| AI-03 | AI Personal Assistant | planned | 10 |  | Realtime voice agent: needs a media worker on ARI External Media (#600). |
| AI-04 | AI Customer Service Agent | planned | 10 |  | Realtime voice agent: needs a media worker on ARI External Media (#600). |
| AI-05 | Knowledge sources | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-06 | Agent settings | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-07 | Spam filter | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-08 | Difficult callers | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-09 | AI fallback | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-10 | Busy check before transfer | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-11 | Custom AI prompt | planned | 10 |  | Belongs to the realtime voice agents (#600); summaries already take a custom prompt (AI-17). |
| AI-12 | AI tools | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-13 | Department-aware routing | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-14 | CSV import of agents | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-15 | Call screening display | planned | 10 |  | Belongs to the realtime voice agents (#600). |
| AI-16 | Recording transcription | done | 10 | `go:TestAStereoRecordingKeepsWhoSaidWhat`<br>`go:TestTranscriptsFollowTheRightsOfTheirRecording`<br>`go:TestLocalEngineTranscribesEnglishAndGerman`<br>`web:shows who said what on each channel, how it was made, and the summary`<br>`e2e:the Call detail shows its clickable transcript under the player and highlights the jumped line` | Local whisper.cpp or any OpenAI-compatible service, language from the box or detected, stereo per channel, retries (speech.md). |
| AI-17 | Call summaries | done | 10 | `go:TestSummariesFollowTheDepartments`<br>`web:refuses numbers out of their range and an instruction over 8000 characters`<br>`e2e:keeps to recordings when asked, names the speaker of each channel, and links to Call detail` | Summaries through text generation, off by default, per department, with an own prompt of up to 8000 characters and a reset (speech.md). |
| AI-18 | Sentiment | planned | 10 |  | Not built; text generation could score a call next to its summary (#601). |
| AI-19 | Diarization | done | 10 | `go:TestLocalEngineKeepsTheChannelsOfAStereoRecording`<br>`go:TestSplitChannelsKeepsEachPartyApart`<br>`web:joins the segments of one speaker in a row and names each channel of a stereo recording`<br>`e2e:keeps to recordings when asked, names the speaker of each channel, and links to Call detail` | Each channel of a stereo recording is transcribed on its own and named after its party (speech.md). |
| AI-20 | Separate AI server | planned | 10 |  | The local speech engine is whisper.cpp as a helper process on the server itself, an optional download per architecture (speech.md); no separate AI server is needed. |
| AI-21 | MCP server | planned | 9 | `go:TestMCPOverHTTP` | The MCP server runs on stdio (neopbx mcp) and over HTTP (POST /api/mcp). |
| AI-22 | AI call scripts | planned | 10 |  | Realtime voice agent as a script: needs a media worker (#600). |
| AI-23 | Programmable extensions | planned | 10 |  | External audio for an app acting as an extension: #600. |
| AI-24 | Voicemail transcription in every installation | done | 10 | `go:TestAVoicemailTranscriptIsMadeAndMailed`<br>`go:TestNothingLeavesTheServerWithTheServiceOff`<br>`e2e:redirects /supervisor/calls/transcripts, finds a voicemail by what the caller said and shows its transcript and summary; axe finds nothing` | No edition gates: local transcription in every installation (speech.md). |

## Security (SEC)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| SEC-01 | IP blocklist | done | 7 | `go:TestRepeatedWrongSIPPasswordsBlockTheAddress`<br>`go:TestASIPScannerIsBlockedAndARealPhoneKeepsCalling`<br>`go:TestTheAddressListCannotLockTheAdminOut`<br>`web:sends the block with its reason and end, and checks the address first`<br>`e2e:blocks a network with an end and removes it again`<br>`go:TestAnAutomaticBlockDoesNotReadTheListAgain`<br>`go:TestALargeListIsCheckedByPrefix`<br>`go:TestManyAddressesGoAtOnceWithoutLockingTheAdminOut`<br>`e2e:removes several addresses at once` | Address list for SIP (Asterisk ACL) and the console, automatic blocks from security events and sign-ins, bulk remove of picked entries or a whole source (#410). |
| SEC-02 | Anti-hacking tuning | planned | 7 | `go:TestFailuresSpreadWiderThanTheWindowDoNotBlock`<br>`go:TestFailedSignInsBlockAnAddressForTheWholeConsole`<br>`web:shows the thresholds in minutes and saves the change in seconds`<br>`e2e:saves a threshold and puts it back` | Thresholds, windows and block times for SIP and the web (Security › Automatic blocks); request rate barriers open (#409). |
| SEC-03 | Shared list of attacker addresses | planned | 7 | `go:TestAFeedBlocksItsAddressesButNeverAKnownOrTheCreatorsOne`<br>`e2e:adds a feed that is off and removes it` | Generic form: address feeds fetched from an https address the admin names (3CX's shared list is its own service). |
| SEC-04 | Console restrictions | planned | 7 | `go:TestTheAllowListLocksTheConsole`<br>`go:TestConsoleAllowFromClear` | The console allow list of Settings › Sign-in with its lock-out guard; the address list also refuses blocked addresses before sign-in. |
| SEC-05 | 2FA | planned | 0 | `e2e:a passkey is added on Your account and then signs in alone, after the password and at a step-up`<br>`go:TestPasskeySignsInWithAndWithoutAPassword`<br>`go:TestTheMandatorySecondFactorCountsAPasskey`<br>`go:TestTheEnvironmentCanRequireASecondFactor` | TOTP and passkeys are built: second factor, sign-in without a password, step-up; the docs page is open. |
| SEC-06 | SSO | done | 0 | `go:TestProviderSignInMakesTheAccountWithMappedRolesAndUsesPKCE`<br>`go:TestAppProviderSignInWithPKCE`<br>`go:TestAProviderSignsAPersonOut`<br>`go:TestALogoutTokenThatProvesNothingEndsNothing`<br>`go:TestTheServerAsksTheProviderWhetherAPersonMaySignIn`<br>`go:TestTheDirectorySyncFollowsTheDirectory`<br>`go:TestTheDirectorySyncHoldsBack`<br>`e2e:signs a new person in through the provider and gives the mapped role`<br>`e2e:Sync now says what the directory gives` | Sign-in through any OIDC provider or an LDAP directory, with sign-out from the provider and a directory sync. |
| SEC-07 | Password policy | planned | 7 | `go:TestThePasswordRulesApplyToNewPasswords`<br>`go:TestPasswordPolicyNamesEveryBrokenRule`<br>`go:TestWeakPasswordsAreFlaggedUntilThePasswordChanges`<br>`e2e:shows the password rules and the call limits of each department` | Password rules on every path that sets a local password, weak passwords flagged at sign-in; hints on the password pages open (#408). |
| SEC-08 | Credential reset | planned | 7 |  |  |
| SEC-09 | Certificates | planned | 1 |  |  |
| SEC-10 | Secure SIP | planned | 1 | `go:TestApplyDeviceFollowsTheProfileOrHoldsTheDevice`<br>`go:TestDeviceHeldToEmergencyCallsStillReachesTheEmergencySink`<br>`go:TestTheTLSTransportTakesOnlyAEADSuites` | TLS for trunks and phones exists in core calling; TLS off, optional or required per device kind and trunk is built (docs/media.md), and a device that cannot meet it keeps emergency calls only. |
| SEC-11 | SRTP | planned | 1 | `go:TestApplyDeviceFollowsTheProfileOrHoldsTheDevice`<br>`go:TestProfilesThatNoDeviceCouldFollowAreRefused` | SDES SRTP off, optional or required per device kind, trunk and device is built (docs/media.md); the three 3CX modes are open (#436). |
| SEC-12 | Encrypted tunnel | done | 14 | `go:TestLinkOverQUICWithAPinnedCertificate`<br>`go:TestPairingCodesWorkOnceAndANewPairingCutsTheOldGatewayOff`<br>`go:TestTheStateFileIsPrivate`<br>`go:TestPairingNeedsHTTPSAndSaysWhatTheServerRefused` | The site tunnel is TLS 1.3 to a certificate pinned at pairing; the gateway's secret comes from a one-time code and is kept 0600 (docs/sbc.md). |
| SEC-13 | Session tokens | planned | 0 |  |  |
| SEC-14 | OAuth clients | planned | 9 |  |  |
| SEC-15 | Firewall checker | planned | 7 |  |  |
| SEC-16 | Backup encryption | planned | 7 | `go:TestRestoreRefusesAWrongPassphraseADamagedFileAndANewerVersion` | A passphrase encrypts the whole backup with age (#237). |
| SEC-17 | Automatic security hotfixes | planned | 7 |  | The server looks for signed releases daily and mails new ones (docs/updates.md); installing them stays a person's choice, no automatic install. |
| SEC-18 | Remote support access | planned | 7 |  |  |

## System administration (SYS)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| SYS-01 | Dashboard | planned | 7 | `go:TestTheOverviewFollowsThePermissionsOfEachPart`<br>`e2e:the overview counts the calls up now and follows them` | The overview shows the link to Asterisk, calls now, registered devices and trunk states (calls.md); licence, updates, storage and backups come with their parts. |
| SYS-02 | Troubleshooting tools | planned | 7 |  |  |
| SYS-03 | Services control | planned | 7 |  |  |
| SYS-04 | Telemetry | planned | 7 |  |  |
| SYS-05 | Backup now | planned | 7 | `go:TestABackupMadeInTheConsoleRestoresOnAnotherServer`<br>`e2e:makes a backup with a passphrase and says when it is ready` | Backup now in Settings › Backups, the API and the command line (#237); mail on failure; docs page on the website still to come. |
| SYS-06 | Scheduled backup | planned | 7 | `go:TestTheScheduleRunsBackupsCopiesThemAndKeepsOnlyTheNewest`<br>`go:TestScheduleNextRun` | Hourly, daily or weekly with retention by count and age (#237). |
| SYS-07 | Backup targets | planned | 7 | `go:TestFolderTarget`<br>`go:TestSFTPTarget`<br>`go:TestS3Target` | Folder, SFTP and S3-compatible targets (#237); FTP and SMB are #253. |
| SYS-08 | Restore | done | 7 | `go:TestARestoreBringsBackTheDatabaseKeysAndFiles`<br>`go:TestAnInterruptedRestoreLeavesTheInstallAsItWas`<br>`go:TestABackupIsRestoredFromEachKindOfTarget`<br>`go:TestATargetCannotPassOffAnotherBackup`<br>`go:TestRestoringFromATargetNeedsTheRightAStepUpAndThePassphrase`<br>`e2e:finds a backup on a target and refuses a wrong passphrase before it is fetched` | Restore with a safety backup and a staged swap, across machines (#237), and straight from a target (#251). |
| SYS-09 | Backup by command line | planned | 7 | `go:TestTheLocalCommandsBackUpAndRestore` | neopbx-server backup and restore, neopbx-docker.sh backup and restore (#237). |
| SYS-10 | Active-passive failover | done | 7 | `go:TestAStandbyTakesOverWhenTheActiveServerStops`<br>`go:TestAStandbyWithoutTheAutomaticRuleOnlyReports`<br>`go:TestTheSettingsOfAStandbyCheck`<br>`go:TestTheStandbySettingsNeedTheRestoreRight`<br>`web:says the server is active, and a system admin without backup.restore gets no save`<br>`e2e:the standby tab says this server is active and checks the standby settings` | A passive standby that keeps itself current from the active server's scheduled backups, probes its health and takes over by command or an optional rule, with a hook for the address (docs/failover.md); no quorum. |
| SYS-11 | Remote storage and archive | planned | 7 | `go:TestArchiveMovesOldRecordingsToTheTargetAndPlaysThemFromThere` | Recordings are copied or moved after N days to a backup target (folder, SFTP, S3) and played back from there; waits for the website docs page. |
| SYS-12 | Recording storage | planned | 4 | `go:TestRetentionDeletesExpiredRecordings`<br>`go:TestEncryptedFilesAnswerRanges`<br>`go:TestEncryptedRecordingOpensWithTheKey` | Files in media/recordings, retention per rule or setting, encryption at rest with the server secret and the optional backup group are built; waits for the website docs page. |
| SYS-13 | Disk protect mode | planned | 4 | `go:TestStorageFullSkipsTheRecordingAndNotTheCall` | A quota or too little free disk stops new recordings with a mail to the admins and never blocks a call; waits for the website docs page. |
| SYS-14 | Maintenance purge | planned | 7 | `go:TestMeasureCountsFoldersRowsAndReadsEachRetention`<br>`web:lists each kind of data with its retention and where it is set`<br>`e2e:the storage tab lists the disks and each kind of data with its retention` | Each kind of data keeps its own retention, purged by the part that owns it, and System › Storage shows them in one place (docs/system.md); no one-off purge of all old data. |
| SYS-15 | Updates | done | 7 | `go:TestNewestPicksTheChannelsNewestSignedRelease`<br>`go:TestAManifestNeedsAValidSignatureFromAKnownKey`<br>`go:TestInstallSwapsKeepsThePreviousBinaryAndAsksForARestart`<br>`go:TestStartupRollsBackAfterThreeFailedStarts`<br>`go:TestApplyPutsTheOldBinaryBackWhenTheNewOneDoesNotAnswer`<br>`go:TestTheUpdatesPageFindsARequestsAndCancelsAnInstall`<br>`go:TestADockerInstallNamesTheCommandAndNeverInstalls`<br>`go:TestSignWritesAManifestAndSumsTheServerAndInstallersAccept`<br>`web:offers the install of a newer release when the server can install it`<br>`e2e:the updates tab finds no newer version in the local release list` | Signed releases (ed25519 manifest, SHA-256), install with rollback, native update service, Docker shows the command (docs/updates.md). |
| SYS-16 | Alerts | done | 7 | `go:TestSystemNotificationsMailEachTopicOncePerInterval`<br>`go:TestAlertSettingsRefuseWhatDoesNotCheckAndSendATest`<br>`go:TestTheWatcherWritesEachChangeOfTheDiskOnce`<br>`web:saves the topics and the extra addresses, one per line, each once`<br>`e2e:a test notification goes to the seeded extra address`<br>`e2e:a topic switched on is saved and shows after a reload`<br>`go:TestTheWatcherWritesAWrongClockAndAFullRecordingStorageOnce`<br>`go:TestTheEndOfEachCertificateIsWrittenAtEachReminderOnce`<br>`go:TestAdminHomeNamesAnEndingAuthorityAndAFullRecordingStorage` | Mails for trunk down, Asterisk lost, disk, recording storage, clock, certificate, backup failed, attack, updates and the standby server, rate-limited per event, on System › Notifications (docs/system.md). |
| SYS-17 | Email server | planned | 7 | `e2e:shows the seeded mail server and outbox, and a test mail arrives`<br>`go:TestMailQueueRetriesAndSurvivesARestart`<br>`go:TestMailSettingsKeepThePasswordAndSendATestMail` | SMTP settings, a queue with retries, the test mail and the security notices are built; the docs page is open. |
| SYS-18 | Email templates | done | 7 | `go:TestATextMayUseOnlyTheVariablesOfItsDefault`<br>`go:TestAnOverrideWinsOnlyInItsLanguage`<br>`go:TestAChangedMailTextGoesOutInItsLanguageOnly`<br>`web:a variable the default does not have blocks the save; a good change sends only that text`<br>`e2e:a changed mail text shows in the preview, is saved and taken back` | Every mail's texts per language with their variables and a preview, on one layout (System › Mail texts, docs/system.md). |
| SYS-19 | Language and time zone | planned | 0 |  |  |
| SYS-20 | Prompt sets | planned | 7 | `go:TestPromptsFromInstalledPacks` | Installed packs and prompt sets are in the API and command line (docs/prompts.md); switching the set per department and the console page are open. |
| SYS-21 | Music on hold settings | planned | 1 | `go:TestUploadedClassPlaysItsFilesInOrder`<br>`go:TestMusicOnHoldThroughTheAPI`<br>`go:TestHoldPlaysTheUploadedClassOfTheHoldingPhone`<br>`e2e:a class made with its order of play takes an uploaded file` | Classes from packs and uploads, shuffled or in order, the default class and a class per department are built (docs/media.md). |
| SYS-22 | Parameters | done | 7 | `go:TestParametersNameTheSourceAndHideSecrets`<br>`go:TestTheAdvancedSettingsSearchAndNameTheSource`<br>`web:lists the settings with their source and sends the search to the server`<br>`e2e:the advanced settings find a setting and say where its value comes from` | Read-only list of every documented setting with its value, source and whether it needs a restart (System › Advanced); environment settings change in the env file. |
| SYS-23 | Network settings | planned | 1 |  | STUN, TURN over UDP, TCP and TLS with credentials from a shared secret for web callers and apps, and the ICE host candidates are on Settings › Media (docs/media.md); the server's NAT settings are on Settings › Network. |
| SYS-24 | Codecs | planned | 1 | `go:TestMediaSettingsThroughTheAPI`<br>`e2e:a codec order and a STUN server save and stay after a reload` | Codec order per device kind, trunks and per device or trunk, with G.722 and Opus, is built (docs/media.md). |
| SYS-25 | Dial code settings | planned | 3 | `go:TestFeatureCodesAreDataAndStayUnique` | Codes are changed and switched off through the API and CLI (PATCH /api/feature-codes); a console page is to come. |
| SYS-26 | Phonebook options | planned | 2 | `go:TestLookupByTheLastDigits`<br>`go:TestTheListFollowsTheChosenOrder`<br>`e2e:the settings say how callers are matched and lists are sorted` | Match by the last digits and sort order are done; a queue's or number's name in the caller ID is open (#2663). |
| SYS-27 | Company and department phonebooks | done | 2 | `go:TestPhonebookImportSkipsWhatDoesNotCheckOutAndExportsWhatItHas`<br>`go:TestCSVReadsOwnAnd3CXHeadersWithEitherSeparator`<br>`go:TestDeletingSeveralPhonebookEntriesFollowsEachDepartment`<br>`e2e:adds a contact to a department, changes it and deletes several at once` | Company phonebooks per department with a console page, CSV and vCard import of up to 1000 entries, export and bulk delete (docs/phonebook.md). |
| SYS-28 | Logging | planned | 7 |  |  |
| SYS-29 | Remote syslog | planned | 7 |  |  |
| SYS-30 | Scheduler | planned | 7 |  |  |
| SYS-31 | General options | planned | 7 |  | Limit call pickup: the pickup rule per department (presence.md). |
| SYS-32 | Templates admin | planned | 7 |  |  |
| SYS-33 | Licence page | planned | 7 |  | The running version is on System › Updates; there is no licence key (NA-01). |
| SYS-34 | Configuration at install | planned | 7 |  |  |
| SYS-35 | Operating system updates | planned | 14 |  |  |
| SYS-36 | Directory browser | planned | 7 |  |  |

## APIs (API)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| API-01 | Configuration API | planned | 9 |  |  |
| API-02 | Configuration API sign-in | planned | 9 |  |  |
| API-03 | Configuration API coverage | planned | 9 | `go:TestEveryConsoleActionHasARouteAndACommand` | TestEveryConsoleActionHasARouteAndACommand checks that every console action has a route in openapi.json and a command or a reason. |
| API-04 | Configuration API bulk operations | planned | 9 |  |  |
| API-05 | Configuration API report functions | planned | 9 |  |  |
| API-06 | Multi-company provisioning by API | planned | 9 |  |  |
| API-07 | Call Control API | planned | 9 | `go:TestConsoleEventsSocketFollowsThePermissions`<br>`go:TestTwoHundredCallsMakeABoundedStream`<br>`go:TestAPIEventsSocketFollowsTheToken`<br>`go:TestAnApplicationRoutesAWaitingCall` | Call control API with route points, DTMF, the live state and the token events socket /ws/api-events (docs/call-control.md); park, record, pickup and listen through the API are open. |
| API-08 | Call state reads | planned | 9 | `go:TestRoutePointRoutes` | GET /api/call-control/state and GET /api/calls/live answer calls, devices and extensions as the token may see them; GET /api/me/calls answers a person's own live calls with the device each is on, for the phone apps (docs/own-devices.md). |
| API-09 | Make call | planned | 9 |  |  |
| API-10 | Participant actions | planned | 9 | `go:TestAnApplicationRoutesAWaitingCall`<br>`go:TestACallNobodyRoutesGoesToTheFallback`<br>`go:TestAnApplicationRejectsAWaitingCall`<br>`go:TestDTMFThroughTheAPIReachesTheOtherParty` | Route points route and reject waiting calls with a fallback after a timeout; hold, transfer, merge, DTMF and hangup act on calls; answer and divert of a ringing call are open. |
| API-11 | Audio streaming | planned | 9 |  |  |
| API-12 | WebSocket events | planned | 9 | `go:TestAPIEventsSocketFollowsTheToken`<br>`go:TestFramesAreEventsWithTheirAudience` | /ws/api-events sends the live events and route point offers to API tokens, scoped like the token; requests over the socket are open. |
| API-13 | Click-to-call API | planned | 9 |  |  |
| API-14 | DN properties | planned | 9 |  |  |
| API-15 | MCP server in the API | planned | 9 | `go:TestMCPModernRequestsWithoutAHandshake`<br>`go:TestMCPLegacyHandshake`<br>`go:TestMCPModernClientsAskThePerson`<br>`go:TestMCPOverHTTP` | neopbx mcp on stdio and POST /api/mcp over HTTP serve the same tools (docs/cli.md). |
| API-16 | APIs in every installation | planned | 9 |  | No edition gates. |

## Hosting and operations (HOST)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| HOST-01 | Install on Debian | planned | 0 |  | Docker Compose (install.sh) or two systemd units (install.sh --native), docs/install.md; install.sh --release checks SHA256SUMS against the release key, which the owner has not made yet. |
| HOST-02 | Install on Windows | deferred by owner | none |  | Linux only; Docker Desktop on Windows is for trying it out. |
| HOST-03 | Virtualisation | planned | 14 |  |  |
| HOST-04 | Proxmox auto-deployment | planned | 14 |  |  |
| HOST-05 | Cloud marketplaces | planned | 14 |  |  |
| HOST-06 | Hardware sizing | planned | 15 |  |  |
| HOST-07 | Session border controller for remote sites | planned | 14 | `go:TestAPhoneBehindTheGatewayRegistersCallsAndFetchesItsFiles`<br>`go:TestCallsThroughTheGatewayCarryAudioBothWays`<br>`go:TestTheRelayPassesOnlyItsSitesDevicesToAsterisk`<br>`go:TestSitePairsAGatewayThroughTheAPI`<br>`web:adds a site with the default gateway settings`<br>`e2e:lists the seeded sites with their gateway and devices; axe finds nothing`<br>`e2e:a site shows its gateway, devices, the phones seen and those found by plug and play` | Remote sites with the neopbx-sbc gateway (docs/sbc.md): one outbound tunnel, phones on the LAN without port forwarding, provisioning passed through. Not done until audio between two office phones stays in the office (#635) and an end-to-end test runs through a real NAT that lets the gateway only connect out (#638); the current end-to-end test uses loopback addresses. |
| HOST-08 | Session border controller cluster | planned | 14 |  |  |
| HOST-09 | Session border controller remote settings | done | 14 | `go:TestSitePairsAGatewayThroughTheAPI`<br>`web:an edit sends the changed settings to the site`<br>`e2e:adds a site after a wrong port is named at its field`<br>`e2e:a pairing code comes with the line that installs and pairs the gateway` | The site's gateway settings (ports, plug and play, log level) are set in the console and reach a connected gateway at once (docs/sbc.md). |
| HOST-10 | Tunnel | done | 14 | `go:TestLinkOverQUICWithAPinnedCertificate`<br>`go:TestLinkOverAWebSocket`<br>`go:TestTheGatewayFallsBackToTheWebSocketAndAnswers503WhileDown`<br>`go:TestBackoffGrowsWithAShareOfChance` | QUIC on UDP 443 with audio as datagrams, a WebSocket on the console's HTTPS port where UDP is blocked, reconnect with backoff (docs/sbc.md). |
| HOST-11 | Split DNS and FQDN | planned | 14 |  |  |
| HOST-12 | Port set | planned | 0 |  |  |
| HOST-13 | Multi-tenant hosting | planned | 14 |  |  |
| HOST-14 | Embedded web server | planned | 1 |  |  |
| HOST-15 | Separate media and AI servers | planned | 14 |  |  |

## Not applicable (NA)

| ID | Feature | Status | Phase | Tests | Note |
|---|---|---|---|---|---|
| NA-01 | Licence keys and editions | not applicable | none |  | NeoPBX is open source under AGPL-3.0: no keys and no editions. |
| NA-02 | Licence banners and expiry | not applicable | none |  | There is no licence that expires. |
| NA-03 | Reseller partner linking | not applicable | none |  | There is no reseller programme. |
| NA-04 | Hosting by the vendor | not applicable | none |  | NeoPBX is self-hosted. |
| NA-05 | Vendor host names and certificates | not applicable | none |  | Admins use their own domain; ACME gets the certificate. |
| NA-06 | Vendor cloud services | not applicable | none |  | Self-hostable parts replace them where a feature needs one. |
| NA-07 | Vendor certification of phones and providers | not applicable | none |  | A list of phones and providers tested by the project instead. |
| NA-08 | Bundled transcription credits | not applicable | none |  | Speech runs locally or with the admin's own key. |
| NA-09 | Mandatory vendor mail | not applicable | none |  | There is no vendor that sends mail. |
| NA-10 | Vendor training and certification | not applicable | none |  | There is no vendor programme. |
| NA-11 | Windows server edition | not applicable | none |  | NeoPBX runs on Linux only. |
