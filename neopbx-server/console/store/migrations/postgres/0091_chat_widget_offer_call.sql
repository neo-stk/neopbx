-- How long a visitor's chat waits for an agent before the widget offers
-- a call instead (#516); 0 offers none. Only with the widget's calls on.
ALTER TABLE chat_widgets ADD COLUMN offer_call_after_seconds INTEGER NOT NULL DEFAULT 0;
