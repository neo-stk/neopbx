# Upgrade notes

What an admin has to do, or will notice, after updating to a version. The newest first; the
release notes of each version repeat its paragraph.

## Call flows that call a number the caller enters

A call flow's steps **Put the call through** and **Call someone** have a new setting for numbers that are filled in during the call:
**May reach**. Published flows work as before, except where the number comes from the caller, for example an extension they
enter: such a step now reaches internal numbers only. With an outside number the call goes to the flow's fallback, or the
caller hears that the service is not available.

Look before the update which of your flows do this: steps with a number such as `{{digits}}`. After the update Admin
Home names them under **Needs attention**. To allow outside numbers, open the step, set **May reach** to **Outside numbers
too** and publish the flow. A number from the caller then goes to countries whose number plan NeoPBX has: Austria, Belgium,
Czechia, Denmark, France, Germany, Ireland, Italy, Liechtenstein, Luxembourg, the Netherlands, Poland, Spain, Switzerland,
the United Kingdom, the United States and Canada. For any other country, name it under **Allowed countries** in **Limits of
outside calls**. That list holds for every outside call: once it has an entry, no call goes to a country it doesn't name,
except your own. Premium, shared-cost and personal numbers stay closed to callers, and so do the satellite and service codes
such as +870 and +979.

A number that a web request or a lookup returns works as before, and the step shows a warning until you
choose what it may reach. **Internal numbers only** is the safe choice. Calling the caller's own number back needs no change.

## Outside calls without a department have a limit

Outside calls that belong to no department, such as a line's default destination that points at an outside number, now count
together against the server's call limits. With the default that is **three at once for all of them**, and three hours each.
One more is refused, and the event log says so once a day at most. If you forward more calls than that this way, raise
**Outside calls at once per extension** under **Settings**, **Sign-in and security**, **Limits of outside calls**. The same number holds for each
extension. Or enter the number the calls come in on,
such as the main number, with a department: then its calls count for that department and have its places. After the update
Admin Home says when more were up at once in the last 30 days than the limit lets through.

## Snom, Mitel and AudioCodes phones load the phonebook

Where **Phones load the phonebook** is on in the provisioning settings, these phones load it too from their next fetch, as
Yealink and Grandstream phones do. On a Snom phone the list replaces the phone's own directory: entries that somebody typed
in at the phone are deleted. To keep them, turn the setting off before the update, or give that phone a phone book address of
its own under **More settings**.

## Grandstream phones leave their own call features to NeoPBX

On Grandstream desk phones the phone's own star codes and local call features are off from the phone's next fetch, so its do
not disturb button can set the person's status. A call forward that somebody set in the phone's own menu may stop then. Set
it in NeoPBX instead: **Settings**, **Forwarding**, or the dial codes.

## Voicemail takes calls a queue, a ring group or a forward passed on

When a queue or a ring group sends a caller on to an extension and nobody answers there, that extension's voicemail now
takes the call. Before, the call ended. When somebody forwards calls to a colleague who doesn't answer, the message now
goes to the colleague's mailbox. Before, it went to the mailbox of the person who was called. If the colleague's mailbox
takes no unanswered calls, the message still goes to the person who was called. When the
colleague's forward sends the call on to a queue or a ring group and nobody answers there, the message goes to the
colleague's mailbox too, no longer to that of the person who was called.

To keep the messages in the first person's mailbox, turn on **Ring here again when nobody answers there** where an
exception sends the calls on, or turn off **Take calls nobody answers** in the colleague's mailbox. Calls from a queue or a
ring group end without voicemail when it is off in the mailbox of the extension they go to.

## Web callers and apps are heard after a change of the network

Somebody who changes their network during a call while muted, for example from Wi-Fi to mobile data, is heard again when
they turn the microphone back on. This starts once this version's Asterisk runs. With Docker and Kubernetes it comes with
the update. An update from the console doesn't bring it to a native install: run
`sudo bash /opt/neopbx/neopbx.sh update --download` at a quiet moment, because calls end then. Until then **Hold** and
**Resume** in the apps brings the sound back.

## Standby servers need a passphrase on the active server's backups

A standby server takes a backup only when its saved passphrase opens it, or when the backup is signed and the standby has
the active server's secret from an earlier restore. Before the update, look at the active server's backup schedule. If it
has no passphrase, set one there and enter the same one on the standby under **Settings**, **Backup and updates**,
**Standby server**.

Open Admin Home of the standby after the update. If a file on the target doesn't pass, it names the file and says why, and
the standby goes on with the backup before it. If **Newest checked backup** is empty under **Standby server**, the standby
waits for the next backup with a passphrase and can't take over until then. In an emergency, restore a backup from the
standby's own list. You confirm it by its name. The hook doesn't run for that, so move the address yourself.

## Your password for backups, backup targets and API tokens

The console asks for your password again before it makes a backup with a passphrase, adds or changes a backup target, changes
the passphrase or the targets of the backup schedule, or makes an API token. Scripts with an API token and the command line
work as before.

## Conversations go with the permission

An SMS or website chat belongs to whoever took it while they have **See shared chats** in its department. When they move to
another department, lose the permission, or their account is disabled, their open chats wait for the others within a minute.
If nobody else can take one, the supervisors of the department get a push. Right after the update this can happen to chats
that are open already.

## Several companies on one server: who sets up a Discord channel

This concerns servers with the switch for several companies on. The first channel of a company in a Discord server is made by
somebody who may connect bots, an owner or system administrator. After that the company's own admins add more there.
Channels that exist go on working. Each one names its department when an owner opens it under **Messaging**, **Discord**,
and can be given to another one there.

## The address of the malware check is a server setting

Changing the address of clamd in the chat's settings needs **Change server settings** besides the permission for the chat.
The address you have stays. The server asks clamd for an answer (`PING`) before it sends a file. If uploads fail after the
update, the server log says why.

## API tokens need a chat permission for the chat

An API token with chosen permissions reads and writes the chats of the person who made it only when **See shared chats** or
**Change chat, live chat and SMS settings** is among them. Without one, its lists are empty and it can't write. If a script
of yours posts to the team chat, make it a new token with **See shared chats** or with all your permissions. Tokens with all
your permissions work as before.

## Only an owner changes the mail server and where sign-ins go

System administrators still see these settings, but only an owner changes them: the mail server, the console address, the
certificate's host name, the addresses of a sign-in provider and the connection to the directory. An owner's API token can
change them too, where tokens may. System administrators still send test mails and test the saved connections, and they
change everything else on these pages. While a group map gives a system role, only an owner changes how groups are read: a
provider's groups claim and the directory's group search. All settings stay as they are.

Before the update, make sure that an owner can sign in. If nobody can, give the owner's account a new password on the server:
`sudo neopbx local reset-password USERNAME`, or with Docker
`docker exec -it -u neopbx neopbx-server neopbx-server reset-password USERNAME`. Add `--sign-in-here` when the owner signs in
through a provider or the directory. If system administrators should go on changing these settings, an owner makes them owners.

## Managers and group admins have the rights of the roles below them

Each department role now has everything the ones below it have, in their departments. New are:

- Managers: **Change department settings**, **Assign and change numbers** and **Change call rules**. The last one covers
  outbound and inbound rules, the block list, the department's emergency line and its route points.
- Group admins: **Pick up, transfer, park and end calls of others**, **Set the status of others** and **Switch office hours
  by hand**.

To take one away, open **People**, **Roles**, the role, untick the right and save. That holds for everybody with the role. A
custom role keeps the rights you gave it.

If you had unticked one of these rights for group admins or receptionists, the roles above still get it now. To see that,
open **Group admin** and **Receptionist** under **Roles** and look which of the six rights are unticked, then untick them for
the role above too: the first three for **Manager**, the other three for **Group admin**.

Somebody in a department gives a role only when they hold all its rights there. The rights every user has don't count, so
a role that only adds people can still add users. If somebody can't give one of your own roles any more, give it
yourself or add the missing rights to theirs. The owner and system administrators give roles as before. A system role you made
yourself gives only what it holds.

## Disabled accounts can only call emergency numbers

The desk phones and SIP phones of a disabled account stay registered and ring, but they call emergency numbers only. Its
PINs for shared phones and voicemail stop working, and it is logged out of shared phones. This also holds for accounts
that are disabled already. Forwards go on. If a phone of somebody who left should call as before, take the account off its
extension.

## After a restore, what you revoked stays revoked

When you restore a backup of the same server, API tokens you have revoked and accounts you have disabled since stay that
way, and passkeys you have removed stay removed. Accounts you have deleted since come back disabled, and you can enable
them. The audit log names them, under `backup.restored`. Open password links, app invitations and address changes end. On
another server, or with a very old backup, only revoked tokens and accounts disabled since stay that way; the entry then says
`earlier_state: false`, so look through the accounts. Passwords and roles are the backup's, as before.

Going back to the version before an update does the same, and everybody signs in again. Phone apps ring again once their
people have signed in, so tell them before you go back. This works from this version on.

## Bind password and client secret when an address changes

Changing the directory's **LDAP server**, **Port**, **Security** or certificate check needs the **Service account password**
again, and changing a provider's **Issuer URL** or **Token endpoint** its **Client secret**. Scripts have to send them along, or they get 400
`directory_password_required` or `client_secret_required`.

## The first system role ends an account's API tokens

An account that gets its first system role loses the API tokens it had, and so does a system administrator who becomes an
owner. If one of its scripts should go on, make it a new
token. Accounts that have a system role already keep theirs: look through them under **API tokens** once.

## Wrong authenticator codes count for seven days

After 60 wrong codes within seven days, an account's authenticator codes are refused for an hour after each further wrong
one, also when right codes came in between. Passkeys and recovery codes still work. A new password or a new authenticator
app starts the count again.

## Groups of a sign-in provider

Somebody whose provider can't name all their groups, such as Microsoft Entra ID with more than 200, keeps their roles,
also when they left a group. The audit log names them (`account.roles_kept`); change their roles by hand then. A sign-in is refused when the provider sends no groups although it did before, doesn't confirm that it granted everything the
server asks for, and the person's roles would change or the person is new. Check the provider's scopes then. If the person is
in no group at the provider on purpose, take their roles away under **People**. An owner always gets in.

## API tokens need a permission for faxes and the personal phonebook

An API token with chosen permissions reaches the fax boxes of the person who made it only when **See faxes of others**,
**Send faxes** or **Change fax boxes** is among them, and their personal phonebook only with **See the phonebook** or
**Change the phonebook**. Without one, its lists are empty. If a script of yours reads faxes or personal contacts, make
it a new token with one of them. A person whose role has none of the fax permissions uses a token with all their
permissions for it. Tokens with all your permissions work as before, except
that one that may only read no longer shows your personal mail to fax address.

## Discord messages need the invitation link once more

A Discord bot added before this version cannot write messages yet. Copy its invitation link under **Settings**,
**Integrations and API**, **Discord**, open it and add the bot to the same server again. Until then calls work without a
message, and the channel's **Test** says what is missing.

- Channels you have stay silent and write no message until you turn that on under **What happens in Discord**. New channels
  write messages and have the joining and leaving sounds.
- Leave "Interactions Endpoint URL" empty in Discord's developer portal, or the buttons do not work.
- **Show the caller's name in Discord** now counts for the message too, and also names a caller from the company phonebook.
  A number goes to Discord only with **Show the caller's number in the message**.
- Calls into a channel end as before until you set a destination under **If nobody takes the call**.

## The recordings archive stops with its target

When the backup target the recordings archive copies to is switched off under **Settings**, **Backup and updates**, the
archive stops too. Up to 1.3.0 it went on copying there. If yours is off, choose another target under **Settings**,
**Recording**. Switching the old one on again can also bring scheduled backups back to it. Recordings already there still
play.

## Phones at a blocked address reach emergency numbers

From an address on the list under **Settings**, **Sign-in and security**, a phone, the web caller or an app with a valid
sign-in now reaches emergency numbers, whoever or whatever blocked the address. Everything else from there stays refused.
Until now a desk phone that had not registered from there within a day could call nobody, and at an address you or a feed
blocked neither could the web caller and the apps.

- This starts once this version's Asterisk runs. With Docker it comes with the update. On a native install run
  `sudo bash /opt/neopbx/neopbx.sh update --download` at a quiet moment. Until then everything is as before, and the text
  above the list says which of the two holds.
- Many desk phones don't dial while they aren't registered, and from a blocked address they can't register. Don't count on
  this for a phone that has to work: remove the entry, or allow the address.
- Others at a blocked address can use up what it may send to emergency numbers. Phones on TLS or TCP keep a part of their
  own.
- With `--sip-firewall` the firewall no longer drops blocked addresses, since it would drop their emergency calls too.
  Asterisk refuses them instead.
- Such a call is under **Security events** with its address, and in the call log.

## New dial codes for call forwarding

`*21*`, `*61*`, `*68*`, `#21`, `#61` and `#68` now switch a person's call forwarding on and off. If one of your own dial
codes gets in the way of one of these, yours stays and the new one goes in switched off under another code. Look at **Dial
codes** after the update and give it a code of your choice there. On a phone whose `#` key dials, the on code with one's own
number switches the forward off too, such as `*21*201` at extension 201.

## Forwarded calls can show the caller's number

Nothing changes until you choose it: forwarded calls go on showing your number. To show the caller's, set **What a forwarded
call shows** to **The caller's number** and turn on **The provider allows other numbers than ours** on each line whose
provider allows it. The update has turned that switch on for lines of htp Business FleX Pure and Smart, because htp allows it
on every line. At easybell, choose CLIP no screening in the customer portal first.

## Phones without a person can forward outside when you allow it

Nothing changes until you turn it on. **Phones without a person may forward outside** under **Settings**, **Calling** lets
the phones of extensions that belong to nobody forward their calls to outside numbers, with `*21*`, `*61*` and `*68*`.
Anyone at such a phone can then do so, and the calls cost money. Turn it on for single extensions on their forwarding page
if only a few need it, and look at their call limits. When you turn it off, the outside forwards these phones set end.

## Lines come back sooner
Calls go out over a line again within seconds of its provider's return, also while the server is down. Over TCP and TLS
it can take up to two minutes when the provider sent nothing back at all, and over UDP about half a minute once the line
is down for 10 minutes. This needs this version's Asterisk image. With an older one the server has the lines checked
again, less often. Nothing to set.

## Backups by root into a folder of their own

`neopbx-server backup --out DIR` as root, as in a nightly cron job, goes on as before: the file is root's in every folder
the server's account can't write to, such as `/root/backups`, `/home/admin/backups` or a USB disk. Into any other folder
the server's account writes the backup, and the file is the account's.

## Signed in as somebody, an admin has the rights both have

**Sign in as** used to give the admin every right of that person. Now the session has only the rights both have. System
administrators have no right to recordings, reports and listening in by default, so signed in as a manager they do not
see those, nor that manager's own recordings. The bar at the top names what is left out. The owner notices nothing. If a
system administrator should see these, give the right to the role under **Roles**.

## A person's status only for who may see it

**See the status and presence of others** now decides alone who sees a person's status, whether they are on a call
included. The rights to view extensions, set a status or change forwarding no longer show it. All built-in roles have
the right and people see their own departments as before; a custom role without it that works with other departments,
and an API token without `presence.view`, no longer see statuses. Tick the right for them if they need it. A call flow's
editor can newly pick only an extension whose status they see; saved flows keep working. A webhook gets presence events
only while the person who set it up has the right: its list says when they stopped.

## Outside calls over a bridge need a daily limit

Only with **Let the other side call outside numbers over this server's trunks**. Turning it on now needs the minutes per
day and your password. A bridge that has it on already keeps working, and Admin Home asks for the limit. A call that
came in over a bridge no longer goes out over another bridge. If a rule relied on that, connect the two servers
directly.

## Help lines at another company's site

Only with several companies and a site in another country. A help line dialled there at a shared phone goes over a line
of the caller's own company in that country, not over the site's. Without such a line the call is refused. Emergency
calls stay as they are.

## A DMARC pass alone no longer proves a mail to fax

Only with mail to fax and a **Trusted mail server** set. The server now wants a DKIM or SPF pass for the sender's domain in
that mail server's `Authentication-Results` header; `dmarc=pass` without one of them no longer counts. Send a test mail to
the fax mailbox and look at the topmost such header. With `dkim=pass` or `spf=pass` for your domain in it there is
nothing to do. With only `dmarc=pass`, one of these helps
([fax.md](fax.md#a-mail-server-that-reports-only-dmarc)):

- have the mail server write the DKIM and SPF results into the same header;
- when it writes one header per filter, set `NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS=on`, once you made sure that it removes
  headers with its own name from incoming mail;
- leave or turn on **Personal secrets prove senders** and have people write to the address in the form to send a fax.

A person whose mail is refused for this gets a mail that says what helps, and the server's log names the missing part.

## Update the gateways of remote sites after the server

Update the server first, then run this on the gateway. It stays paired:

```sh
curl -fsSL https://raw.githubusercontent.com/neo-stk/neopbx/v1.2.1/install/sbc/install.sh | sudo sh -s -- --version 1.2.1
```

Do it while nobody is on the phone:
a call that is up at the site loses its sound when the server or the gateway restarts, and until both are back the site
needs a mobile phone for emergency calls. An old gateway goes on working as before. With the new one, emergency calls get
their sound first when many calls come at once, and phones are told at once that the server is away.

The restart of this update still takes as long as before: a site is away for up to 40 seconds, emergency calls included, and
its phones ring once they have registered again, because the server did not keep their ports yet. Restart a phone to have it
register at once. From the next restart on, a site is back about a second after the server is up, and its phones ring right
away.

When the server is gone without a stop, as after a power cut, somebody who dials 112 at a site still waits up to about 30
seconds until the phone says that the call does not go through. Nothing dials again by itself. At a site without a mobile
phone, people have to hang up and dial again until the call goes through, so restart the server while nobody is there.

## Too many wrong codes pause the authenticator app

After 20 wrong codes within an hour, each after the right password, an account's codes from the authenticator app are
refused for an hour, from every address. Passkeys and recovery codes still work, and whoever is signed in stays. The
person, the owners and the system administrators get a mail. Somebody then knows the password: change it. If the person
has neither a passkey nor a recovery code and cannot wait, run `neopbx-server reset-password USERNAME` on the server.

The right password alone no longer resets the count of failed sign-ins: ten wrong passwords and codes together from one
address lock the account there for 15 minutes.

## Desk phones that ask for their address again wait for you

A desk phone set up over DHCP option 66 or 242, or SIP PnP, gets the address of its settings only while its provisioning
window is open. Phones that work go on working and keep fetching their settings from their own address.

Open the phone's window (**Desk phones**, the phone, **Open the window**) after a factory reset, after **Get a new URL**, and
after you move the phone to another device. Admin Home names the phones that wait under **Needs attention**. After a new URL
most phones look for it only after a factory reset, or you enter it on the phone.

Yealink, Avaya, Mitel and Algo phones and Snom's desk and conference phones change over once they have fetched their
settings from this version. They do so by themselves at their next start or check. Avaya phones fetch only at a start, so
restart them once. A Yealink phone set up over DHCP or SIP PnP restarts one more time at its first start after the update.
A phone has changed over when its **Fetch log** says "The phone got its configuration." after the update. Until then it gets
its address as before: give it a new URL only after that.

From then on Yealink, Avaya and Mitel phones and the Snom C520 and C620 ask NeoPBX directly and no longer the server that
DHCP or SIP PnP names. If your server gets another name or port, keep the old one answering until each phone has fetched its
settings once after that. To move a phone to another phone system, reset it to factory settings.

Snom's DECT bases (M300, M400, M700, M900) and AudioCodes phones work as before.

If you go back to 1.1.x and update again later, open the window of each Avaya and Mitel phone before it starts the next time.

## A native install updated from the console keeps its Asterisk

The console updates the server and leaves the running Asterisk alone, so 1.1.0's build goes on after the update. That works,
and Admin Home does not remind you. To get the new build, run `sudo bash /opt/neopbx/neopbx.sh update --download` at a
quiet moment, because calls end when Asterisk is replaced. With Docker the new build comes with the update.

## An https address may not lead to http

A sign-in provider, text service, address feed or call flow request at an https address that redirects to http is refused now.
Enter the address it answers at in the end, with https.

## The browser extension and http

The extension takes plain http only for the computer it runs on. If it was paired with another http address, it asks to be
paired again. Give the server a certificate and pair it with the https address.

## Site gateways need the update too

A slow download at a remote site, such as a phone's firmware, no longer holds up the site's calls. This takes the new
version on the server and on the gateway. An old gateway goes on working as before.

## Networks with only IPv6

Only if your network reaches IPv4 addresses through NAT64 with a prefix of its own from `64:ff9b:1::/48`. Mail relays, IMAP
mailboxes, printers, door cameras and webhooks at such an address are refused unless the allowed networks name it.
Addresses under `64:ff9b:1::/96` go on as before.

## Automatic blocks after failed SIP requests count TCP and TLS alone

Failed SIP requests over UDP block no address any more. The security events list them as **Sender not proven**. The
limits per address and per phone hold for UDP as before. If you relied on blocks of UDP scanners, add their addresses
by hand or use an address feed (**Settings**, **Sign-in and security**, **Attack protection**).

An automatic block after failed SIP requests now holds for SIP alone. The console, the web caller and the apps stay
open at that address, so emergency calls from them go out. After failed sign-ins, whoever is signed in at the address
already goes on; nobody signs in from there until the block ends. Entries an admin or a feed made shut off both, as before.

The addresses of your lines, of registered phones and of the gateways of remote sites are not blocked automatically any
more. If an entry from before holds one of a provider or a gateway, remove it by hand.

Give a sign-in you wrote yourself into `custom/pjsip*.conf` a long random password. Automatic blocks count wrong
passwords over TCP and TLS. Devices, bridges and apps already have one the server made.

## Setting a status and changing forwarding are two rights

**Set the status of others** used to cover their forwarding too. Forwarding, exceptions and the status schedule of others
now have a right of their own, **Change the forwarding of others**. Managers, custom roles and API tokens that had the
old right have both after the update. The built-in **Receptionist** role sets the status alone. If your receptionists
also change where a colleague's calls go, tick the new right for that role under **Roles**. A script that gives a role
or a token `status.edit` and needs forwarding adds `forwarding.edit`.

## Managing how somebody signs in who can open or set up a door

For a person whose extension opens a door, or who has the right **Set up doors and who may open them**, that right is
now also needed for a password link, an app invitation, another mail address, another sign-in source, turning off the
second factor and **Sign in as**. Managers do not have it by default: the owner or a system administrator helps those
people, or gives managers the right. Links and invitations a manager made for them before stop working.

## Whoever the identity provider no longer lets in is stopped everywhere

Only with **Ask the provider about each person every (hours)** set. When the provider refuses a person, their passkeys,
app sign-ins and API tokens now stop too, until they sign in at the provider again. A script that runs with the API token of
such an account stops with it. When the provider's answer was lost, the person signs in there again within 7 days. The
last owner who can sign in is not stopped.

## Faxes show their box's number

Only if an outbound rule sets the number its calls show. A fax now shows the number of its fax box where the line has
it, so that answers arrive in the box. Before, it showed the rule's number.

## No name from a lookup provider for an hour after an emergency call

Only with a lookup provider. An incoming call in that hour may be the emergency service calling back, so its number is
not sent to a provider. Contacts in the phonebooks still give names.

## The highest fax speed now holds

**Settings**, **Mail and fax**, **Highest speed** had no effect: faxes ran as fast as both machines could. Now they keep to
it, at 4800, 9600 or 14400 bit/s (7200 allows 9600, 12000 allows 14400). If you set a lower speed once, faxes take
longer after the update. Set it back to 14400 if your line carries it.

## Algo devices prove themselves with their factory certificate

NeoPBX now checks the certificate Algo has put into its devices since 2019 when one fetches its settings from the phones'
own port, as it does for Snom phones. A device that proved itself once needs the certificate from then on.

With **Device certificates** on **Require**, Algo devices without Algo's certificate get no settings after the update:
those made before 2019, and those with a certificate of your own in place of Algo's (delete `sipclient.pem` in the
device's `certs` folder). With **Check when sent**, the default, nothing changes for them.

For Snom and Algo devices alike, a certificate that is not the maker's now counts as none. Before, a Snom phone with
one was always refused. The fetch log says what each certificate was.

Algo's certificate authority ends on 14 December 2028. Admin Home reminds you from a year before. Without a NeoPBX
version that has the next one, Algo devices then count as devices without a certificate.

## Desk phones check the server, and a new certificate waits for them

NeoPBX now gives desk phones what they need to check the server's certificate, with their settings. Panasonic, Snom
C520 and C620 and Algo devices did not check it before. After the update the server asks them to fetch their settings, and
from the fetch after that they refuse a server whose certificate they cannot check. Leave them switched on. When the
server uses its own certificate, Admin home counts phones that need the authority by hand.

A certificate from another authority, or one without the host name your phones use, no longer comes into use at once
while phones are not ready for it. **Settings**, **Network and certificates** names those phones and why, and Admin home
counts them. Until then browsers get the old certificate too. The new one comes into use when every phone is ready, when
you choose **Use it now**, or an hour before the old one ends. Panasonic, Snom C520 and Grandstream GAC2570 phones hold only
one authority, so with them you have to go ahead yourself. A script that uploads a certificate finds it under `waits`
in the answer until it is in use; `neopbx certificates use-now` puts it into use.

## Desk phones answer pages and intercom calls by themselves

Yealink desk phones on firmware 83, 84 or 86, Snom desk phones, Mitel and Panasonic KX-HDV phones answer pages and
intercom calls by themselves, and take calls from your server alone. They do so from the next time they fetch their
settings. To have it at once, choose **Resync** for the phone.

## Calls of the web caller go on without a camera

With this version's Asterisk image, a call of the web caller stays up for as long as audio arrives, also when nobody has a
camera on. Before, it ended after 45 seconds when **Video calls between colleagues** was on for the department, as it is by
default. If you switched that off because of it, you can switch it on again. On an older image the call still ends, and Admin
home says that the image is older.

## The external address

Behind a router without an external address, Admin home now says that calls may have no sound, also when your provider
copes with that. Enter the router's public IPv4 address (**Settings**, **Network and certificates**), or a host name your
router keeps current if that address changes.

With an external address set, lines without a From domain now tell their provider that address in From and
P-Asserted-Identity instead of the server's private one, unless the provider is in the local networks. If a provider
expects something else there, enter it as the line's **From domain**. A server without an external address that has a
public address of its own names that one. Admin home may name a problem with the external address or the local networks
that was there before.

If the external address is a host name, the server looks it up every minute, and calls keep the last address while the
name has no answer. A change of the external address or the local networks needs no restart of Asterisk any more. After
a new address the lines sign in again. Until the name had an address for the first time, calls to outside numbers are
refused on lines whose provider would be told a private address, and Admin home says so. Emergency calls still go out.
Only a public address of the name counts: if yours leads to a private one on purpose, enter the address itself.

With SIP over IPv6 on, a line whose provider's name has no IPv4 address moves to IPv6. Every other line stays on IPv4.
SRV records count before the name's own addresses, and a line follows when its provider changes them.

A line whose provider is a host name is now resolved by the server, which writes the addresses for Asterisk. Calls on
such a line keep working while the name server is away, as the external address does, and the line no longer follows its
provider's NAPTR records, so its IP version is the same whether or not the provider publishes them. This needs the new
Asterisk image (build level 11); update the image with the server. An older image resolves a line's names itself as
before. While a server is down, the inbound fallback no longer dials its outside number over a line that has no address
to name to its provider (the call would have no sound); the fallback's own devices still ring.

## Copies of voicemail and faxes say which server made them

Only with an archive for voicemail or faxes. After a restore, a message or a fax goes back into its box only from a copy
this server made. New copies have a code in their name. For the ones that are there the server writes `older-copies.txt`
into its folder on the target within the first hour after the update. Let that run once before you restore an old backup:
a copy the server cannot tell from another file is listed under **Files without an entry** and can only be deleted then.

## A phone that Asterisk is slow to ring

When Asterisk does not answer as the server dials a phone, the server now tries again for up to half a minute instead of
taking the phone for out of reach. A caller hears the ringing for that much longer before forwarding or voicemail takes
the call, and only then. A parked call waits on its slot meanwhile.

## Recordings that were stopped during a call

Without stereo, a recording that is stopped while the call goes on now ends exactly there, however many keys were pressed
before. That needs this version's Asterisk image. On an older image the server leaves out a little more, so such a file
can lack its last moments, about 0.04 seconds for each key pressed.

## Greetings of IVR menus

Uploaded greetings of menus are now in the media folder and in every backup. Backups from before do not hold them:
make a new one after the update.

## Backups hold uploaded music and meeting recordings

Backups were without both. From this version on uploaded music on hold is always in, and so are meeting recordings
unless you leave them out: with **Leave out** for a backup by hand and in the schedule. If you keep recordings of
meetings, look at the free space where your backups go.

## A second server with the same id on a backup target

Only with a backup target. When a copy of a whole install or a backup restored on another machine uses the same target,
neither of the two removes backups or copies there any more, and Admin home of both says so. Say on one of them that it goes
on (**Settings**, **Backup and updates**, the target's menu), and give the other one a target of its own. After you moved to a
new machine with a backup, do that once there.

## Copies of recordings say what they were made of

Only with an archive for call recordings. New copies have a code in their name. For the ones that are there the server
writes their size and SHA-256 into `copies-in-recordings.txt` within the first hour after the update. Let the archive run once
before you restore an old backup: a copy the server cannot tell from another file can only be deleted then.

## Uploads while a drive is away

Only if greetings, prompts, music on hold or chat files are on a drive of their own. While that drive is away, uploads are
refused, and Admin home names the folder. If you restored a backup without voicemail, the greetings count as away too: put an
empty file `.neopbx-files` into `voicemail/greetings` in the media folder.

## Hidden numbers in old rows of the call log

From this version on, a caller who withholds their number is anonymous everywhere, and NeoPBX does not keep the
number, also when your provider passes it on. Rows of the call log from before the update stay as they are. If your
provider passed such numbers on, some of those rows show them, and nothing marks which ones: NeoPBX did not note that
the caller had hidden the number. They go with the call log's retention. Blocks for `anonymous` now apply to these
callers too, and a block of a number catches a person who hides it. A fax still shows the station ID the sender's
machine transmits.
## After a restore, files the database does not know are kept and listed

Voicemail, faxes, recordings, prompts and chat files made after the backup stay on the server and on the backup
targets when you restore it. Admin home says how many there are, and **Settings**, **Backup and updates** lists them under
**Files without an entry**: take back what you need, delete the rest. After 30 days the server deletes voicemail,
faxes and prompts on its own disk that still have no entry. The first start after this update is where the server
begins to notice a database that was put back by hand; one put back before it is not noticed.

## Voicemail, faxes and meeting recordings while their drive is away

Only if one of them is on a drive of its own. What comes while the drive is away now waits in `voicemail-waiting`,
`fax-waiting` or `meeting-recordings-waiting` in the data folder, and the server moves it once the drive is back.
What an earlier version wrote while the drive was away is still below its mount point: unmount the drive, copy the
folder from there, mount the drive and put the files into the same folders on it.

## Copies of recordings get a folder for each server

Only with an archive for call recordings. New copies go into `recordings/<server id>/` on the target. Older ones
stay in `recordings/`, still play and go with their recording. Within the first minutes after the update the server
writes `copies-in-recordings.txt` into its folder, which says which of the older ones are its own. After a restore it
lists only those under **Files without an entry**, so let the archive run once before you restore an old backup.

## Each server removes only its own backups from a shared target

Only when several servers copy their scheduled backups to one target. Each server's schedule now counts and removes
only its own there, so the target holds as many backups as all the servers keep together: look at its free space. A
backup the server cannot read as its own stays, so delete those of a server that is gone by hand.

## No key reaches a door station while the server is down

Only with door stations. While the server is down, a caller Asterisk connects with a station can talk but opens no
door, whatever they press. People open doors again once the server is back.

## Some old recordings get a deletion date

A recording that a stop or an update of the server cut off had no deletion date in earlier versions and stayed
for ever. Within the first hour after the update each gets the date its rule or the setting gave it when it was
made, but at least a week from then. To keep one, download it in that week. Recordings made while you kept them for
ever stay, and so do messages from call flows without a date and those of whose time the audit log, which keeps a
year, no longer tells. The audit log says how many got a date
(`recording.dated`).

## Call recordings while their drive is away

Only if the call recordings are on a drive of their own. New ones made while it is away now wait in the folder
`recordings-waiting` of the data folder, and the server moves them once the drive is back. Those an earlier
version made while the drive was away are still below its mount point: unmount the drive, copy the folder
`recordings` from there, mount the drive and put the files into the same folders on it.

## Meeting recordings on a drive of their own

The folder with the meeting recordings gets the file `.neopbx-files` within the first hour, when the oldest
recording and most of the 100 oldest are there. From then on nothing in it is deleted while its drive is away. If
Admin home says that the files of meeting recordings are missing although the drive is there, some files are lost:
create an empty file named `.neopbx-files` in the folder.

## Scripts that change recording rules

An API token gets 403 `retention_token` for more changes of recording rules: also for one that takes calls from a
rule that keeps them longer, such as a new rule for a department without days of its own while the rule for the
whole server has more than the setting. Make such changes in the console.

## Desk phones can load the phonebook

Only with Yealink or Grandstream desk phones. They can load NeoPBX's phonebook by themselves now: the colleagues and
contacts their person sees, and on a phone whose extension has no account those of its department, for everybody who
walks past it. On a server that was set up before this version this is off. To use it, turn on **Phones load the
phonebook** in the provisioning settings (**Admin**, **Devices**, **Desk phones**). Phones with a phonebook address of
your own keep it. For Grandstream phones that address now goes out without `https://` in front, as their guide asks.

## No transcripts for an hour after an emergency call (migration 0129)

Only if voicemail or recordings are transcribed. A call that may be the emergency service calling back gets no
transcript, no summary and no mood score, and neither does a voicemail message from a help line. The server cannot
tell a call back from another call, so for an hour after an emergency call that holds for every caller from outside
to that department. The recordings, the messages and their mails come as before. Transcripts made before stay.

## A lookup provider goes off with its last department

Only if a lookup provider names departments. When the last one it names was deleted, the provider served every
department from then on. Now it goes off. Look at your providers under **Admin**, **Integrations** if you deleted a
department before.

## Messages from call flows are kept for 30 days of their own (migration 0125)

Messages callers leave in a call flow show up under Recordings. They stay for 30 days, whatever
**Keep recordings for (days)** says, also when that keeps recordings for ever. Set another time under Settings,
Recordings, **Keep messages from call flows for (days)**, or with a recording rule's own days. If you ran a
development version that kept them as long as recordings, the update deletes none of them earlier: each keeps
the end it was given, and one without an end stays until you delete it under Recordings. One that would go in
less than 30 days after it was recorded stays for 30 days, unless a recording rule's own days say less.

A recording whose file could not be made had no end and stayed in the list for ever. New ones go when their
rule's or the setting's days are over, like every recording.

A call flow's record step has a new output, **Could not be recorded**. Published flows work as before until you
connect it.

## Recordings of emergency calls get no transcript

Only if a recording rule records emergency calls and recordings are transcribed. From this version on such a
recording gets no transcript, also not on request. Transcripts made before stay until their recordings are deleted.

## Transcripts are made once the call is over

Only if recordings are transcribed. A call that is transferred has several recordings; the transcript of an earlier
one now waits for the end of the call. A call on which someone objected to being recorded gets no transcript, not
even of a part recorded before.

## A standby needs room for the largest backup

A standby stops the download of a backup larger than `NEOPBX_BACKUP_UPLOAD_MAX_BYTES` (20 GiB). If the
active server's backups are larger, set it higher on the standby before the update.

## Scripts no longer make the server keep less

An API token gets 403 `retention_token` when it lowers how long calls, recordings, voicemail, faxes, chats,
meeting recordings, logs or scheduled backups are kept. Set less in the console, where a person confirms
their password; keeping more works from a script as before. The same goes for emptying the event log
(`neopbx event-log purge` is gone), for more frequent backups that then reach less far back, and for switching
off or moving the archive of voicemail, faxes or chats.

## The server looks for the earlier copies on an archive's target

Before it copies recordings, voicemail or faxes to a backup target or removes a copy there, the server now
looks whether the target holds the earlier copies.

- The access key of an S3 target needs `s3:ListBucket` besides the rights on the objects, as backups and
  the chat archive already do. Without it nothing is archived, and Admin home shows the storage's answer.
- When something else deletes old copies, such as a lifecycle rule of the bucket or a script on the NAS, the
  oldest ones are missing and Admin home may say that the target is away. Nothing is lost, but nothing more is
  archived there until you create the empty file Admin home names.

## The server looks for the call recordings before it deletes one

The first hour after the update the server writes the file `.neopbx-files` into the folder `recordings` of the
media folder, when the oldest recording the database names and most of the 100 oldest are there. If they are
not, such as after a backup without the recordings was restored, Admin home says **The files of call recordings
are missing** and no recording is deleted, not even for its age. When the files are lost for good, create an
empty file `.neopbx-files` in that folder.

## Backup targets that are folders or SFTP servers

- The next backup writes the file `.neopbx-files` into the target's folder. Leave it there: without it the
  server takes the drive for missing.
- While a target's drive is away, the server keeps its own scheduled backups past their number and days. Before
  they fill its disk it makes no new one, and Admin home says that the backup failed.
- Two targets can no longer be saved at the same place. Two you have already stay and work; use one of them.

## Extensions that open a door need the right to set up doors

Only once you set up a door station. Nobody needs to do anything at the update: there are no doors yet. After that,
whoever may open a door is a matter of who has an extension on its list. So giving such an extension to another
person, setting up a phone for it, showing its SIP login, logging it in at a shared phone for somebody and setting
its PIN need the new right `door.edit` as well, for managers too. Only the owner and the system administrator have
it. If a manager should set up phones for people on a door's list, give the manager role **Set up doors and who may
open them** under Roles.

## Shared desk phones keep calling while nobody is logged in

Only with shared desk phones (**Admin**, **Devices**, **Hot desking**). A phone you share after the update calls
emergency numbers and the hot desking code alone while nobody is logged in. Phones shared before the update still
call whatever the extension they belong to may, so anybody who walks past can call at your cost. To change that,
open the phone's **Settings…** on the Hot desking page, set **While nobody is logged in** to **Emergency calls
only** and save, once for each phone.

## Backups on a target are signed

Backups made from this version on carry a signature of the server, and **Restore from here…** in a
target's menu restores one without a download. Backups made before have no signature: without a
passphrase, the page warns before it restores one and asks for its name.

## Several companies at one provider: enter every number

Only with several companies on one server that share a line or have lines at the same provider. A call that
arrives on one company's line for a number of another company's line there now goes to that number's own
line. Until now it went to the default destination of the line it arrived on. A call for a number no line
has, or without a number, is refused on these lines, because nothing says whose it is. So look at them
before the update and enter every number, also those that only go to the line's default destination. If
callers report "number not in service" afterwards, the call log shows the number to enter. A call back from
the emergency service is not refused within an hour of the emergency call. Two lines that name one provider's
server by different host names count as the same provider once one of them was saved after the update, as long
as both names lead to the same addresses. A line only one company uses, at
a provider no other company has a line at, keeps sending numbers it does not know to its default
destination, and servers with one company change nothing.

## Premium numbers of the server's country are refused

Until now a server got the refused ranges of Germany at its first start and kept only those when it was
set to another country. After the update a server in Austria, Switzerland, France, Italy or Luxembourg
gets that country's premium ranges once (Outgoing rules, **Refused ranges**). If your people call one of them,
remove the range there; it does not come back.

## Bridges by address need pairing again to show who is free

Only for a bridge to another NeoPBX server that was made with **By address** before this version, when you
want keys that show who is free, ringing or busy over there (**Show the other side who is free, ringing or
busy**). Update both servers, delete the bridge on both, make a new one and pair with its code. Until
then such a bridge shows nothing; calls over it go on as before. Bridges where one server registers at the
other need nothing.

## Lines at Telekom, Placetel, fonial and Vodafone

- A Telekom DeutschlandLAN line with **All numbers in one registration** can now sign in that way (RFC
  6140) once Asterisk is updated with the server. Lines you already have keep signing in for their one
  number. To switch one over, open it, turn on **Register all numbers at once**, save, and make a call
  in both directions. If one fails, turn it off again. New lines sign in for all numbers.
- A Placetel line now sends your number in P-Preferred-Identity, which is what Placetel shows. Until
  now it sent P-Asserted-Identity.
- A fonial line now sends your number and the number you dial as +49..., reads the called number from
  To, and offers G.722 and fax with T.38.
- A Vodafone Anlagen-Anschluss Plus line now names Vodafone's domain in From.

## The dial code *88 takes your own call from another device

`*88` brings the call a person has on another of their devices to the phone that dials it. If one of
your dial codes starts with `*88`, or `*8` is one, the new code is switched off (`#88#`): give it another
one under Lines, **Dial codes**.

## Owners and system admins confirm their address once

A password reset of an account with a system role goes only to an address its holder confirmed
through the link mailed to it (decisions P151e, P151f). After the update, owners and system admins
have to confirm their address once before reset mail reaches them: the account page says
"Confirm your address so a password reset can reach you." with **Send a confirmation link**, and
the same note shows once after each sign-in until they do. Until then a reset asked for at the
sign-in page sends nothing. Owners still get every notice about changes; those are not reset mails.
Another owner, or `neopbx-server reset-password` on the server, helps an owner who forgot the
password meanwhile.

## API tokens and the settings that decide where a sign-in goes

API tokens no longer change the settings that decide where a sign-in, a password reset or a sign-in
mail goes, unless the server allows it (decisions P148, P148a, P151, P151a, P151b, P151c). Scripts that set
up servers have to allow it once; the rest notice little. What changes:

- A new setting, **API tokens may change sign-in and mail server settings** under Settings,
  Server, is off on every server, an updated one too. Only the console switches it, after a
  step-up. While it is off, a token gets 403 `token_sign_in_settings_off` for a change of single
  sign-on providers, the directory connection, the mail server (host, port, connection type, user
  name, password), the texts of sign-in mails, the certificate's host name, the phone and desktop
  apps' sign-in settings, and the backup target of a standby server with automatic take-over. The
  same goes for system roles: giving or taking one, changing what `system_admin` or a custom role
  based on it holds, and disabling, enabling or deleting an account that has one. In the console
  these now ask for the password again (a step-up).
- While it is on, the owners with an email address are mailed of each such change by a token. Of a
  change of the mail server, which decides where mail goes, or of a system role, which decides who
  the owners are, they are told before it, through the mail server as it is; when that mail cannot go out (mail is off, no owner has an address, the
  server refuses it), the change is refused with 409 `relay_notice_not_sent`. Of every other
  change they are told after it. The one exception is a server on which no mail server was ever
  saved: a token may set the first one, and the owners are told through it afterwards. A server
  whose mail was switched off is not such a server.
- In the console, changing or deleting the backup target of a standby server with automatic
  take-over now needs a step-up, like the other settings in this list.
- A test of the directory connection that names another host, port, connection type,
  certificate check or certificate authority than the saved one needs the bind password in the
  request, from the console and from scripts alike (400 `directory_password_required`): the stored
  password goes only to the server it was saved for. A mail server change without the password
  answers 400 `mail_password_required` before anything else, as it did for the console.
- A restore, the standby server's settings and a takeover are started only in the console or on
  the server (`neopbx-server restore`), never by a token: 403 `restore_needs_console` or
  `standby_needs_console`. The command line has no `neopbx backups restore`, `standby update`
  or `standby take-over` any more.
- A person's name, a token's name and the mail sender's name may not hold what a mail program
  turns into a link: anything with a scheme such as `https://` or `mailto:`, with `www.`, or a host
  name followed by a path (400 `name_has_link`). Plain dotted names such as "J.Robert" or "backup.sh"
  can be saved. A mail names a token, an app or a passkey only when the name holds nothing a mail
  program may link (an `@`, a word with a dot that looks like a host name, a bracketed address,
  digits with dots); otherwise it says "an API token", "an app" or "a passkey". A new
  username may not start with `www.`. The texts of sign-in mails carry no link, address or host name
  of their own (400 `mail_template_link`). Values saved before stay, and a save that keeps them goes
  through, but mails leave out one that holds a link: a person is greeted by username, the sender shows the address alone, and a text with a link falls back to its
  default.
- The name of a click-to-call token comes from the browser extension's name; a part that holds a
  link is left out of it, and the pairing always goes through.

## Stop the old servers before the new one starts

An update converts the transcripts of encrypted recordings once ([speech.md](speech.md)). Stop
every NeoPBX server of the old release before the new one starts, including one on another machine
that uses the same PostgreSQL database: the finished conversion does not look again for plain text
an old server writes afterwards. A backup waits for the conversion and shows how far it got; if
the conversion makes no progress, the backup says so and copies nothing.

## Fax without setup, and one fax entry in the console (migration 0063)

Every person with an extension and every department now has a fax box of its own, and the console
has one place for faxes ([fax.md](fax.md#in-the-console)). Nothing needs doing; what changes:

- Migration 0063 makes the missing boxes: one for each person with an extension and one for each
  department, named after them. Boxes, numbers and fax detection from before stay as they were. A
  person's box from before belongs to the person who has its extension now.
- A person's own box is theirs alone (decision P107). Before, `fax.view` in the department read
  every box of it; now a colleague's own box is read by its person only. `fax.edit` still manages
  it, retries and cancels its faxes, and sends from none.
- Numbers entered after the update do not listen for fax machines: an updated server gets
  **New numbers take faxes** set to **None** (a new server has **Every new number**). Change it
  under Settings, Mail and fax. Numbers that took faxes before keep doing so.
- In the console, faxes and boxes are under Supervisor, Calls, Faxes, with the tabs Faxes and
  Boxes. The page Incoming calls, Fax numbers is gone: its address leads to the Boxes tab, and a
  number, a line and a person each have a fax switch on their own page (**This number also takes
  faxes** on a number), which acts at once. The fax settings stay under Settings, Mail and fax. People read and send their faxes in
  the web caller's Fax tab, where Settings shows their fax number and mail to fax address.

## A fax shows how far it got, and fax calls count as faxes (migration 0064)

A fax now has a stage (waiting, dialling, connected, sending page 3 of 7, waiting for the next try,
done, failed, cancelled) in the API, the console's live events, webhooks and `neopbx fax show
--follow`, and it can be cancelled mid-page ([fax.md](fax.md#progress)). Nothing needs doing; what
changes:

- The manager user `neopbx-security` that NeoPBX writes into `manager.conf` may now send the actions
  of the class `call` (`write = call`, it was `none`), which the server needs to read a running
  fax's page. The next configuration write after the update makes the change; with
  `NEOPBX_ASTERISK_AMI_PORT=0` faxes still run and show their stages, but no page while they run.
- A fax's `error` is one of a fixed list. Faxes from before keep the codes they had (`hung_up`,
  `barred`, ...); new ones say `line_dropped` or `number_not_allowed` with Asterisk's word in `detail`. A fax
  to a number that is no fax machine (`not_a_fax`) or that the outbound rules refuse is no longer
  tried again.
- Migration 0064 adds `pages_done` to the faxes: the pages that went out. Faxes sent or received
  before get their page count there.
- Calls that became faxes count in the call reports' new column `faxes` and no longer as answered
  or missed calls, ring or talk times, a person's calls or queue visits; the line reports count
  them as before. The live calls, the call log and a person's own calls say `kind: fax` with the
  box. Reports of earlier periods change too, since faxes are found by their journal segment: a fax
  received or sent before the update moves from the voice figures to `faxes`. A fax sent before the
  update that never connected (busy, no answer) has no such segment and still counts as a voice
  call.

## Calls to help lines keep no number (migration 0058)

Calls to help lines of the server's country (116 123, the TelefonSeelsorge, the Swiss 143 and the
others of [calling.md](calling.md#help-lines)) now keep their place in the call log without the
number: the log, a person's own calls, exports, reports, webhooks and the live board say "Help
line", and such a call is never recorded and cannot be listened to. Nothing needs doing. Calls in
the journal from before the update keep the number they had; the update rewrites no history.
NeoPBX has no way to delete single calls: to remove the older ones sooner, shorten **Call journal**
in the calling settings (`neopbx emergency update-settings --journal-retention-days <days>`), and
the next hourly clean-up deletes the calls older than that with their legs. Entries of the audit
log from before the update that name a number (a call started or transferred through the API) stay
for the audit log's year, recordings of earlier calls until their own retention removes them, and
backups made before the update hold all of it until you delete them. Help lines are also
refused as internal numbers from now on; an extension that already has the number of a short code
help line (116 123 in Germany) still gets calls dialled to it, so give it another number.

## The caller's language reaches queues and voicemail

A language the caller picked, with a voice menu's language key, a caller-number rule or a call
flow's language step, now also wins over a queue's or a voicemail box's own language: the queue's
announcements and the box's greeting play in the caller's language when the server has its sound
pack. Before, queues and boxes always spoke their own language ([queues.md](queues.md),
[voicemail.md](voicemail.md)).

## Call flows that send calls round

A call that went through call flows 20 times takes the flow's fallback only once and only when it
is not a call flow; otherwise the caller hears that the service is not available. Before, two flows
whose fallbacks were each other could pass the call between them without end. The designer now
warns at a transfer or fallback into flows that send the call back (`transfer_round`)
([call-flows.md](call-flows.md)).

## Provider accounts that must sign in at their provider again (migration 0053)

A provider gets **Sign in at the provider again after (days)**, off by default. Nothing changes
until an admin sets it. With it set, a provider account whose last sign-in at its provider is older
loses its passkey sign-in, sessions, app sessions and API tokens until it signs in there again
([identity.md](identity.md#the-provider-sign-in)). The update takes each provider account's last
sign-in of any kind as its last one at the provider, so turning the setting on can end the sessions
and tokens of people who signed in by passkey only for longer than that. The provider's sheet says how
many accounts stop at once before you save (`GET /api/settings/oidc/providers/{id}` with
`if_fresh_sign_in_days`).

## Call flow recordings need the caller to be heard

A call flow's recording step keeps a recording only when the caller said something into it: at
least half a second louder than -45 dBFS. A caller who says nothing until the silence limit, or
waits and hangs up, now takes "if nothing was recorded", and no mail goes out for them. The two
values are under More settings of the step (**Quieter than this is silence** and **Speech
needed**); flows saved before take the defaults. A caller who hangs up after a message now also
gets every step after it that needs no caller, such as a lookup before the mail, where the flow
used to stop at the first one ([call-flows.md](call-flows.md)).

## Directory entries followed by their unique id (migration 0052)

Directory accounts now follow their entry by its unique id (`entryUUID`, or `objectGUID` in Active
Directory), not only by its DN. Nothing needs doing: the job "directory entries" reads the id of
every directory account at its next run, and each sign-in keeps it. After that, renaming or moving
an OU only changes the accounts' DNs, and an entry deleted and made again at the same DN is
noticed: its account is disabled with its passkeys and API tokens ended, until an admin gives it
the new entry with `forget-directory-entry`. Check under Settings, Directory, with **Test
connection** and a name, that the server found the id; a directory without one keeps the DN rule,
and **Hold back from (%)** should then be lower than the share of people in your largest OU
([identity.md](identity.md#accounts)). Accounts the job could not check for a day show on the
Admin home as **N directory accounts could not be checked**. With departments or companies,
**N accounts share a confirmed address** now counts only pairs whose both accounts the admin sees.

## Addresses that link single sign-on (migration 0050, 0.0.158)

**Link accounts by e-mail address** now links a provider's person only to a local account whose
address is confirmed: set or vouched for by an admin, or confirmed through the link mailed to it.
The update leaves every address that existed unconfirmed, except a directory account's, because
until now anyone could type any address under Your account. On a server where a provider had
**Link accounts by e-mail address** on, the first provider sign-in of a person whose local account
was not linked yet gets "no account" (or a new account, with **Create accounts at sign-in**) until
the address is confirmed. After the update, the Admin home shows **N addresses do not link to
single sign-on** under Needs attention. Open it: People lists those accounts with **Address not
confirmed**. Check that each address is its person's, then mark them with **Mark addresses as
confirmed** (or one by one on the person's page), or ask the people to open Your account and
press **Send a confirmation link**. From the command line: `neopbx users reach --flag
email_unconfirmed`, then `neopbx users confirm-emails --ids ...`. An address confirmed on two
accounts links neither; the Admin home shows those as **N accounts share a confirmed address**
([accounts.md](accounts.md#e-mail-addresses)).

## Directory accounts whose entry is gone (migration 0051)

A directory account whose entry the directory no longer has, or Active Directory marks disabled,
can no longer sign in with a passkey, and the server disables it within 30 minutes, which ends its
sessions and stops its API tokens. It enables it again when the entry is back; an entry that was
deleted and made again may be another person's, so that account comes back with its passkeys,
API tokens and second factor ended. Nothing is
disabled while the directory cannot be reached, or when it says too many entries are gone at once
([identity.md](identity.md#accounts)). Giving a directory account another entry
(`forget-directory-entry`) and a provider's link now also reset the extension's voicemail PIN and
PIN for shared phones; the people affected are told by mail, and the admins hear which desk phones
kept working.
