-- A phone's files take its device's transport since #436, so the phone
-- and its endpoint in Asterisk can no longer disagree. Before, a device
-- made for a phone was always UDP while the phone was given provisioning's
-- transport (TLS unless an admin saved another). The devices of phones and
-- of DECT handsets move to that transport, so each phone keeps the
-- transport it registers with. Only the stored transport changes.
UPDATE devices SET transport = CASE
        WHEN EXISTS (SELECT 1 FROM server_config WHERE key = 'provisioning.settings' AND value LIKE '%"transport":"udp"%') THEN 'udp'
        WHEN EXISTS (SELECT 1 FROM server_config WHERE key = 'provisioning.settings' AND value LIKE '%"transport":"tcp"%') THEN 'tcp'
        ELSE 'tls' END
WHERE transport IN ('udp', 'tcp', 'tls')
    AND (id IN (SELECT device_id FROM phones WHERE device_id IS NOT NULL) OR id IN (SELECT device_id FROM phone_handsets));

-- What the endpoints of a phone's devices did when it last fetched a file
-- (mediaconf.PhoneEndpoints). A phone whose devices' endpoints differ from
-- it is told to fetch its files again at the server's start and when SIP
-- over TLS comes on or goes off (#2573). Empty until the next fetch, so
-- every phone that fetched before is told once at the first start.
ALTER TABLE phones ADD COLUMN served_endpoint TEXT NOT NULL DEFAULT '';
