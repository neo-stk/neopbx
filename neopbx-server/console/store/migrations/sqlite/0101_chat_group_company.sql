-- The company of a group chat without a department (#766), stored when it
-- is made in multi-company mode and, for older groups, when the mode goes
-- on: the department of its creator then, 0 when the creator had a system
-- role or no department (a group of no single company). NULL is not yet
-- stored. Nothing about the creator changes it later. No reference: a
-- deleted department leaves its groups to the system roles.
ALTER TABLE chat_conversations ADD COLUMN company_id INTEGER;

-- A server already in multi-company mode stores its groups' companies now,
-- as switching the mode on does (chat.StoreGroupCompanies).
UPDATE chat_conversations SET company_id = (SELECT CASE WHEN co_n.system_role <> '' THEN 0
        ELSE COALESCE((SELECT MIN(co_nm.department_id) FROM memberships co_nm WHERE co_nm.account_id = co_n.id), 0) END
    FROM accounts co_n WHERE co_n.id = chat_conversations.created_by)
WHERE kind = 'group' AND department_id IS NULL AND company_id IS NULL AND created_by IS NOT NULL
    AND EXISTS (SELECT 1 FROM server_config WHERE key = 'accounts.multi_company' AND value = '1');
