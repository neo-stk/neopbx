-- One whole number calls reach although a refused range holds it (#2695);
-- prefix is that number. 0 is a refused range, as before.
ALTER TABLE refused_ranges ADD COLUMN allowed INTEGER NOT NULL DEFAULT 0;
