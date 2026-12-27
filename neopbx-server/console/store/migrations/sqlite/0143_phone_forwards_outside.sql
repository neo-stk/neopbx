-- Whether the phone of an extension without a person may forward its calls to
-- an outside number by dial code (#3260): the extension's own choice (server,
-- on or off). The server allows none until an administrator changes it.
ALTER TABLE extensions ADD COLUMN phone_forwards_outside TEXT NOT NULL DEFAULT 'server';

-- by_phone: a dial code set the forward last, so it ends with the permission.
ALTER TABLE call_forwards ADD COLUMN by_phone INTEGER NOT NULL DEFAULT 0;
