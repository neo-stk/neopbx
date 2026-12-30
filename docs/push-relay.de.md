# Push für die Handy-App

NeoPBX weckt die Handy-App bei Anrufen, Chatnachrichten, neuen Sprachnachrichten, Faxen und wenn
jemand auf dein Meeting wartet. Die App liest die Details von deiner Telefonanlage. Unter Einstellungen → Allgemein → Push für die
Handy-App kannst du den Dienst ausschalten oder ein eigenes Relay auswählen. Standardmäßig
verwendet NeoPBX `https://push.neopbx.org`. Auf der Seite Telefonanlage siehst du die Registrierung
und die Zustellzahlen seit dem Start der Telefonanlage.

## Datenschutz

Das Relay erhält das Push-Token des Geräts, die Plattform, die Art des Wecksignals und eine
zufällige Kennung. Apple und Google erhalten das Push-Token und ein Signal mit der zufälligen
Kennung. Name und Nummer der anrufenden Person, Chattexte, Sprachnachrichten und Faxe bleiben auf
deiner Telefonanlage. Das Relay protokolliert bei Zustellfehlern einen kurzen Hash des Tokens.
Die Kennung allein berechtigt niemanden, Daten von deiner Telefonanlage abzurufen. Da das Relay
keine Geräteliste führt, kann ein registrierter Server ein ihm bekanntes Push-Token nur mit seiner
eigenen Server-Kennung und innerhalb seines Ratenlimits ansprechen. NeoPBX speichert Push-Tokens
versiegelt und gibt sie nie über die API zurück; die App verwirft Wecksignale unbekannter Server.

Bei einem Anruf meldet die iOS-App CallKit sofort einen Anruf mit einer allgemeinen Bezeichnung.
Danach liest sie die Anrufdaten von deiner Telefonanlage und aktualisiert die Anzeige. Eine
App mit bestehender SIP-Registrierung klingelt über SIP. Hat ihre Verbindung 40 Sekunden lang
nichts gesendet, bekommt sie zusätzlich ein Wecksignal, weil das Telefon die App eingefroren haben
kann. Wenn ein anderes Gerät den Anruf
annimmt oder die anrufende Person auflegt, schickt NeoPBX ein zweites Signal. Auf iOS kann das
System dieses Signal verzögern. Die App prüft deshalb den Anrufstatus auch bei der Verbindung
zur Telefonanlage.

## Grenzen

Beim offenen Relay kann sich jeder registrieren. Darum gelten die Grenzen für die Adresse, von der
eine Anfrage kommt, und für die Server-Kennung. Wer mehr Kennungen registriert, bekommt dadurch
keinen größeren Anteil.

| Grenze | Standard | Einstellung |
|---|---|---|
| Wecksignale des ganzen Relays | 300 pro Sekunde | `NEOPBX_RELAY_WAKES_PER_SECOND` |
| Wecksignale von einer Adresse | 60 pro Sekunde | `NEOPBX_RELAY_SOURCE_WAKES_PER_SECOND` |
| Wecksignale einer Server-Kennung | 30 pro Sekunde | `NEOPBX_RELAY_SERVER_WAKES_PER_SECOND` |
| Registrierungen von einer Adresse | 60 pro Stunde | `NEOPBX_RELAY_SOURCE_REGISTRATIONS_PER_HOUR` |

Eine Adresse ist eine IPv4-Adresse oder ein IPv6-/64-Netz. Hinter einem Reverse-Proxy trägst du
dessen Netze in `NEOPBX_RELAY_TRUSTED_PROXIES` ein. Wird es knapp, lässt das Relay nur noch
Anrufe durch und teilt die Hälfte seiner Rate gleichmäßig auf die Netze auf, die gerade senden
(IPv4 /24, IPv6 /48). Eine Telefonanlage mit wenigen Anrufen kommt so auch dann durch, wenn
andere so schnell senden, wie sie können. Chat und Sprachnachrichten lassen Anrufen immer einen
Teil übrig. Gegen jemanden mit Adressen in sehr vielen Netzen hilft nur ein geschlossenes Relay
mit `NEOPBX_RELAY_REGISTRATION_KEY`. Nach einer Änderung startest du das Relay neu. Die
Einzelheiten stehen in der [englischen Dokumentation](push-relay.md#limits).

## Eigenes Relay

Baue das Image mit `docker build -t neopbx-relay relay` oder kompiliere die Go-Anwendung im Ordner
`relay`. Für einen eigenen App-Build brauchst du eine Apple-Push-Signaturdatei oder ein
Dienstkonto für Firebase Cloud Messaging, passend zu deiner App-Kennung. Verwende für die
Schlüssel Dateien, auf die nur der Betreiber und der Relay-Dienst zugreifen können. Das Relay
startet auch ohne Provider-Schlüssel und zeigt in `/health`, welche Plattformen aktiv sind.

Das [Compose-Beispiel](examples/neopbx-relay.compose.yml) veröffentlicht das Relay nur lokal.
Stelle es über HTTPS mit einem Reverse-Proxy bereit. Alternativ kannst du die
[systemd-Unit](examples/neopbx-relay.service) verwenden und Zertifikat und Schlüssel direkt
angeben. Wähle anschließend in der Telefonanlage Eigenes Relay, gib seine HTTPS-Adresse ein
und registriere den Server. Bei geschlossener Registrierung brauchst du den Registrierungsschlüssel.
Ein Browser verlangt für diese Änderung eine erneute Anmeldung.

Steht das Relay in einem privaten Netz, etwa `10.0.0.0/8`, erreicht die Telefonanlage es nur,
wenn du dieses Netz in `NEOPBX_PUSH_RELAY_NETWORKS` angibst (CIDR, mit Komma getrennt). Andere
private Adressen bleiben gesperrt.

Die [englische Dokumentation](push-relay.md) beschreibt die Umgebungsvariablen, das Protokoll,
die Schlüsselrotation und die Schnittstellen der App.
