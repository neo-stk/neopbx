-- easybell's SIP-Trunk with a separate sign-in name (template
-- easybell-sip-trunk, variant separate-auth) registers the main number and
-- signs in with the SIP user name since #105. Lines saved before have the
-- sign-in name in auth_login and what they register as in login. The
-- sign-in name moves to login, where the variant reads it now, and what
-- they register as to registration_user, which only these lines have: they
-- register and sign in exactly as before.
UPDATE trunks SET inputs = (inputs::jsonb || jsonb_build_object(
        'registration_user', COALESCE(inputs::jsonb ->> 'login', ''),
        'login', inputs::jsonb ->> 'auth_login',
        'auth_login', ''))::text
WHERE template_id = 'easybell-sip-trunk' AND variant = 'separate-auth'
    AND COALESCE(inputs::jsonb ->> 'auth_login', '') <> '';
