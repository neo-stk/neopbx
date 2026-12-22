-- An extension an admin leaves out of the directories people
-- pick colleagues from (#401). Every extension there is stays listed.
ALTER TABLE extensions ADD COLUMN hide_in_phonebook INTEGER NOT NULL DEFAULT 0;
