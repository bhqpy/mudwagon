CREATE TABLE messages (
  id INTEGER PRIMARY KEY,
  subject TEXT NOT NULL,
  body TEXT NOT NULL,
  from_addr TEXT NOT NULL,
  to_addr TEXT NOT NULL,
  received_at TEXT NOT NULL,
  flag_read INTEGER NOT NULL DEFAULT 0,
  uid TEXT UNIQUE NOT NULL,
  protocol TEXT NOT NULL DEFAULT 'imap',
  folder TEXT NOT NULL DEFAULT 'Inbox',
  account_key TEXT NOT NULL DEFAULT 'mail'
);

CREATE TABLE folders (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  uidvalidity TEXT NOT NULL,
  uidnext INTEGER NOT NULL DEFAULT 1,
  protocol TEXT NOT NULL DEFAULT 'imap'
);