CREATE TABLE mail_accounts (
  id INTEGER PRIMARY KEY,
  person_id TEXT NOT NULL,
  credential_key TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  is_default INTEGER NOT NULL DEFAULT 0,
  protocol TEXT NOT NULL DEFAULT 'imap',
  -- IMAP/SMTP server settings (user-provided)
  imap_host TEXT,
  imap_port INTEGER DEFAULT 993,
  smtp_host TEXT,
  smtp_port INTEGER DEFAULT 465,
  -- JMAP server setting (user-provided)
  jmap_host TEXT,
  use_oauth INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);

CREATE INDEX idx_mail_accounts_person ON mail_accounts(person_id);
CREATE INDEX idx_mail_accounts_default ON mail_accounts(person_id, is_default);