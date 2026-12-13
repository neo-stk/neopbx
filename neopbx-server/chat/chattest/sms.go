package chattest

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

var EmergencyRecipients = []string{
	"112", "1 1 0", "+49 (0) 112", "\u202f112\u202f", "\u00a01\u00a012\u00a0",
	"1\u200b12", "11\u00ad2", "１１２", "١١٢", "+49\u2009\u202f1\u20601 2", "0\u202f0049 (0) 112",
	"\ufeff1\u200e1\ufe0f2", "1‑1/2", "＋４９（０）１１２", "𝟙𝟙𝟚", "#31#0\u200b0049112",
}

func CheckRows(t *testing.T, db *store.DB, contacts, conversations, messages int) {
	t.Helper()
	var gotContacts, gotConversations, gotMessages int
	if err := db.QueryRow(t.Context(), `SELECT (SELECT COUNT(*) FROM chat_contacts),
		(SELECT COUNT(*) FROM chat_conversations), (SELECT COUNT(*) FROM chat_messages)`).Scan(&gotContacts, &gotConversations, &gotMessages); err != nil {
		t.Fatal(err)
	}
	if gotContacts != contacts || gotConversations != conversations || gotMessages != messages {
		t.Fatalf("contacts, conversations, messages: %d, %d, %d, want %d, %d, %d", gotContacts, gotConversations, gotMessages, contacts, conversations, messages)
	}
}

func SetRecipient(t *testing.T, db *store.DB, number string) {
	t.Helper()
	if _, err := db.Exec(t.Context(), `UPDATE chat_contacts SET address = ? WHERE channel = 'sms'`, number); err != nil {
		t.Fatal(err)
	}
}
