-- A department's own longest internal or incoming call (#406): the calls
-- that are no outside call. NULL takes the server's value.
ALTER TABLE department_call_limits ADD COLUMN max_internal_call_seconds INTEGER;
