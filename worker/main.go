//go:build wasip1

package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// defaultAccountKey is used when no account is specified.
const defaultAccountKey = "mudwagon"

// accountRow is a mail account from the mail_accounts table.
type accountRow struct {
	ID            int64  `json:"id"`
	CredentialKey string `json:"credential_key"`
	DisplayName   string `json:"display_name"`
	IsDefault     int    `json:"is_default"`
	Protocol      string `json:"protocol"`
	ImapHost      string `json:"imap_host"`
	ImapPort      int    `json:"imap_port"`
	SmtpHost      string `json:"smtp_host"`
	SmtpPort      int    `json:"smtp_port"`
	JmapHost      string `json:"jmap_host"`
	UseOAuth      int    `json:"use_oauth"`
	Status        string `json:"status"`
}

// getAccountByKey loads an account by credential_key for the current person.
func getAccountByKey(personID, credentialKey string) (*accountRow, error) {
	query := "SELECT id, credential_key, display_name, is_default, protocol, imap_host, imap_port, smtp_host, smtp_port, jmap_host, use_oauth, status FROM mail_accounts WHERE person_id = ? AND credential_key = ?"
	rset, err := rows(query, personID, credentialKey)
	if err != nil {
		return nil, err
	}
	if len(rset) == 0 {
		// fallback: credential_key is unique, try without person filter
		rset, err = rows("SELECT id, credential_key, display_name, is_default, protocol, imap_host, imap_port, smtp_host, smtp_port, jmap_host, use_oauth, status FROM mail_accounts WHERE credential_key = ?", credentialKey)
		if err != nil {
			return nil, err
		}
	}
	if len(rset) == 0 {
		return nil, fmt.Errorf("account %q not found", credentialKey)
	}
	r := rset[0]
	status := "approved"
	if len(r) > 11 {
		status = col(r[11])
		if status == "" { status = "approved" }
	}
	return &accountRow{
		ID:            mustAtoi64(col(r[0])),
		CredentialKey: col(r[1]),
		DisplayName:   col(r[2]),
		IsDefault:     mustAtoi(col(r[3])),
		Protocol:      col(r[4]),
		ImapHost:      col(r[5]),
		ImapPort:      mustAtoi(col(r[6])),
		SmtpHost:      col(r[7]),
		SmtpPort:      mustAtoi(col(r[8])),
		JmapHost:      col(r[9]),
		UseOAuth:      mustAtoi(col(r[10])),
		Status:        status,
	}, nil
}

// getAccounts loads all accounts for the current person.
func getAccounts(personID string) ([]accountRow, error) {
	rows, err := rows("SELECT id, credential_key, display_name, is_default, protocol, imap_host, imap_port, smtp_host, smtp_port, jmap_host, use_oauth FROM mail_accounts WHERE person_id = ? ORDER BY is_default DESC, display_name", personID)
	if err != nil {
		return nil, err
	}
	var out []accountRow
	for _, r := range rows {
		if len(r) < 11 {
			continue
		}
		out = append(out, accountRow{
			ID:            mustAtoi64(col(r[0])),
			CredentialKey: col(r[1]),
			DisplayName:   col(r[2]),
			IsDefault:     mustAtoi(col(r[3])),
			Protocol:      col(r[4]),
			ImapHost:      col(r[5]),
			ImapPort:      mustAtoi(col(r[6])),
			SmtpHost:      col(r[7]),
			SmtpPort:      mustAtoi(col(r[8])),
			JmapHost:      col(r[9]),
			UseOAuth:      mustAtoi(col(r[10])),
		})
	}
	return out, nil
}

// hostForAccount returns the IMAP host for an account, falling back to {{setting:imap}}.
func hostForAccount(acc *accountRow) string {
	if acc.ImapHost != "" {
		return acc.ImapHost
	}
	return "{{setting:imap}}"
}

// portForAccount returns the IMAP port for an account, falling back to 993.
func portForAccount(acc *accountRow) int {
	if acc.ImapPort > 0 {
		return acc.ImapPort
	}
	return 993
}

// smtpHostForAccount returns the SMTP host for an account, falling back to {{setting:smtp}}.
func smtpHostForAccount(acc *accountRow) string {
	if acc.SmtpHost != "" {
		return acc.SmtpHost
	}
	return "{{setting:smtp}}"
}

// smtpPortForAccount returns the SMTP port for an account, falling back to 465.
func smtpPortForAccount(acc *accountRow) int {
	if acc.SmtpPort > 0 {
		return acc.SmtpPort
	}
	return 465
}

// jmapHostForAccount returns the JMAP host for an account, falling back to {{setting:jmap}}.
func jmapHostForAccount(acc *accountRow) string {
	if acc.JmapHost != "" {
		return acc.JmapHost
	}
	return "{{setting:jmap}}"
}

// authHeaderFor returns an Authorization header for the given credential key.
func authHeaderFor(accountKey string) string {
	if accountKey == "" {
		accountKey = defaultAccountKey
	}
	return "Bearer {{oauth:" + accountKey + "}}"
}

// sendAction sends a mail through Leafen's mail settings (SMTP via leafen_mail).
// Supports attachments via file IDs and multiple accounts via accountKey.
//go:wasmexport send
func sendAction() int32 {
	told := readTold()
	if told.Person == nil {
		return fail("send is for a person only")
	}

	type input struct {
		To         string   `json:"to"`
		Subject    string   `json:"subject"`
		Body       string   `json:"body"`
		Files      []string `json:"files"`
		AccountKey string   `json:"accountKey"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.To == "" {
		return fail("a mail needs a recipient")
	}

	accountKey := in.AccountKey
	if accountKey == "" {
		accountKey = defaultAccountKey
	}

	acc, err := getAccountByKey(told.Person.ID, accountKey)
	if err == nil && acc.Status == "pending" {
		return fail("Dieses Konto wartet noch auf Freigabe durch einen Admin.")
	}

	letter := map[string]any{
		"to": map[string]string{"email": in.To, "language": told.Language},
	}
	if in.Subject != "" {
		letter["subject"] = in.Subject
	}
	if in.Body != "" {
		letter["text"] = in.Body
	}
	if len(in.Files) > 0 {
		letter["files"] = in.Files
	}

	answer := struct {
		Link struct {
			ID string `json:"id"`
		} `json:"link"`
		Left string `json:"left"`
	}{}
	if err := ask(leafenMail, letter, &answer); err != nil {
		if ref, ok := err.(*hostRefusal); ok {
			return fail(ref.Message)
		}
		return fail(err.Error())
	}
	if answer.Left != "" {
		return fail("mail not sent: " + answer.Left)
	}

	// Store the sent mail in our own database with a "sent" folder marker
	preview := makePreview(in.Body)
	hasAtt := 0
	if len(in.Files) > 0 {
		hasAtt = 1
	}
	err = exec("INSERT INTO messages (subject, body, body_text, body_html, preview, from_addr, to_addr, received_at, uid, protocol, folder, account_key, is_read, has_attachments) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'smtp', 'Sent', ?, 1, ?)",
		in.Subject, in.Body, in.Body, "", preview, told.Person.ID, in.To, told.Now, answer.Link.ID, accountKey, hasAtt)
	if err != nil {
		log.Printf("could not store sent mail: %v", err)
		// Don't fail the send just because storing failed
	}

	// Also append the sent mail to the IMAP "Sent" folder for this account
	sendAcc, err2 := getAccountByKey(told.Person.ID, accountKey)
	if err2 == nil {
		err2 = appendToSentFolder(smtpHostForAccount(sendAcc), smtpPortForAccount(sendAcc), accountKey, told.Person.ID, in.Subject, in.Body, in.To)
		if err2 != nil {
			log.Printf("could not append to Sent folder: %v", err2)
		}
	}

	return output(map[string]any{"ok": "mail sent", "folder": "Sent", "accountKey": accountKey})
}

// appendToSentFolder appends a sent mail to the IMAP "Sent" folder for a specific account.
func appendToSentFolder(host string, port int, accountKey, personID, subject, body, to string) error {
	socket, _, err := socketLoginAs(host, port, true, accountKey)
	if err != nil {
		return err
	}
	defer socketClose(socket)

	rfc822 := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n\r\n%s",
		toldPersonName(personID), to, subject, toldNow(), body)

	cmd := fmt.Sprintf("a005 APPEND \"Sent\" (\\Seen) {%d}\r\n%s\r\n", len(rfc822), rfc822)
	if err := socketWrite(socket, []byte(cmd)); err != nil {
		return err
	}
	_, err = imapReadTagged(socket, "a005")
	return err
}

// syncAction fetches messages from IMAP for a specific account.
//go:wasmexport sync
func syncAction() int32 {
	told := readTold()

	type input struct {
		AccountKey string `json:"accountKey"`
	}
	var in input
	_ = json.Unmarshal(told.Input, &in)

	accountKey := in.AccountKey
	if accountKey == "" {
		accountKey = defaultAccountKey
	}

	acc, err := getAccountByKey(told.Person.ID, accountKey)
	if err != nil {
		msg := "account not found: " + accountKey + ". Add it first."
		notifyErrorToPerson("Synchronisierung", msg, accountKey)
		return fail(msg)
	}
	if acc.Status == "pending" {
		msg := "Dieses Konto wartet noch auf Freigabe durch einen Admin."
		return fail(msg)
	}

	imapHost := hostForAccount(acc)
	imapPort := portForAccount(acc)

	socket, user, err := socketLoginAs(imapHost, imapPort, true, accountKey)
	if err != nil {
		if ref, ok := err.(*hostRefusal); ok {
			return fail(ref.Message)
		}
		return fail(err.Error())
	}
	log.Printf("IMAP logged in as %s (account: %s, host: %s), socket %d", user, accountKey, imapHost, socket)

	tag := 1
	nextTag := func() string { tag++; return fmt.Sprintf("a%03d", tag) }
	runCmd := func(cmd string) (string, error) {
		t := nextTag()
		if err := socketWrite(socket, []byte(t+" "+cmd+"\r\n")); err != nil {
			return "", err
		}
		return imapReadTagged(socket, t)
	}

	// CAPABILITY
	if _, err := runCmd("CAPABILITY"); err != nil {
		socketClose(socket)
		return fail(err.Error())
	}

	// LIST folders
	listResp, err := runCmd("LIST \"\" \"*\"")
	if err != nil {
		log.Printf("LIST failed: %v", err)
		listResp = ""
	}
	folders := parseIMAPList(listResp)
	if len(folders) == 0 {
		folders = []imapFolder{{Name: "INBOX", Type: "inbox"}}
	}

	// Choose folders to sync: inbox + common special folders + a few custom
	var selected []imapFolder
	seenType := map[string]bool{}
	for _, f := range folders {
		if f.Type != "custom" {
			if !seenType[f.Type] {
				selected = append(selected, f)
				seenType[f.Type] = true
			}
		}
	}
	// ensure inbox
	if !seenType["inbox"] {
		selected = append([]imapFolder{{Name: "INBOX", Type: "inbox"}}, selected...)
	}
	// add some custom folders (max total 8)
	for _, f := range folders {
		if len(selected) >= 8 {
			break
		}
		if f.Type == "custom" {
			selected = append(selected, f)
		}
	}

	totalSaved := 0
	syncedFolders := []string{}

	for _, f := range selected {
		storeName := folderStoreName(f.Name, f.Type)
		selectResp, err := runCmd("SELECT " + imapQuote(f.Name))
		if err != nil {
			log.Printf("SELECT %s failed: %v", f.Name, err)
			continue
		}
		_ = selectResp

		searchResp, err := runCmd("SEARCH ALL")
		if err != nil {
			log.Printf("SEARCH %s failed: %v", f.Name, err)
			continue
		}
		numbers := parseSearchNumbers(searchResp)
		if len(numbers) == 0 {
			// still record folder
			_ = exec("INSERT OR IGNORE INTO folders (name, uidvalidity, uidnext, protocol, account_key, type, remote_id) VALUES (?, '', 1, 'imap', ?, ?, ?)", storeName, accountKey, f.Type, f.Name)
			syncedFolders = append(syncedFolders, storeName)
			continue
		}
		// limit to last 100 messages per folder
		if len(numbers) > 100 {
			numbers = numbers[len(numbers)-100:]
		}
		first := numbers[0]
		last := numbers[len(numbers)-1]
		fetchResp, err := runCmd(fmt.Sprintf("FETCH %d:%d (RFC822)", first, last))
		if err != nil {
			log.Printf("FETCH %s failed: %v", f.Name, err)
			continue
		}

		msgs := parseIMAPMultipleFetch(fetchResp)
		saved := 0
		for i, rawMsg := range msgs {
			if rawMsg == "" {
				continue
			}
			subject, fromAddr, toAddr, receivedAt, bodyText := parseEmail(rawMsg)
			msgID := extractMessageID(rawMsg)
			if msgID == "" {
				msgID = fmt.Sprintf("imap-%s-%s-%d", accountKey, storeName, i+1)
			}
			// stable uid per account+folder+message
			uid := accountKey + "|" + storeName + "|" + msgID
			preview := makePreview(bodyText)
			err = exec("INSERT OR IGNORE INTO messages (id, subject, body, body_text, body_html, preview, from_addr, to_addr, received_at, uid, protocol, account_key, folder, is_read, has_attachments) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'imap', ?, ?, 0, 0)",
				uid, subject, bodyText, bodyText, "", preview, fromAddr, toAddr, receivedAt, uid, accountKey, storeName)
			if err != nil {
				log.Printf("could not store message %s: %v", uid, err)
				continue
			}
			saved++
		}
		totalSaved += saved
		syncedFolders = append(syncedFolders, storeName)
		_ = exec("INSERT OR IGNORE INTO folders (name, uidvalidity, uidnext, protocol, account_key, type, remote_id) VALUES (?, '', 1, 'imap', ?, ?, ?)", storeName, accountKey, f.Type, f.Name)
		log.Printf("synced folder %s (%s): %d messages", f.Name, storeName, saved)
	}

	socketClose(socket)
	return output(map[string]any{
		"synced":     fmt.Sprintf("saved %d messages from IMAP", totalSaved),
		"protocol":   "imap",
		"accountKey": accountKey,
		"folders":    syncedFolders,
	})
}

// jmapsyncAction fetches messages from a JMAP server via leafen_relay.
// Uses OAuth bearer token if connected, falls back to Basic Auth.
//go:wasmexport jmapsync
func jmapsyncAction() int32 {
	told := readTold()

	type input struct {
		AccountKey string `json:"accountKey"`
	}
	var in input
	_ = json.Unmarshal(told.Input, &in)

	accountKey := in.AccountKey
	if accountKey == "" {
		accountKey = defaultAccountKey
	}

	acc, err := getAccountByKey(told.Person.ID, accountKey)
	if err != nil {
		msg := "account not found: " + accountKey + ". Add it first."
		notifyErrorToPerson("JMAP-Synchronisierung", msg, accountKey)
		return fail(msg)
	}
	if acc.Status == "pending" {
		return fail("Dieses Konto wartet noch auf Freigabe durch einen Admin.")
	}

	jmapHost := jmapHostForAccount(acc)
	authHeader := authHeaderFor(accountKey)

	// 1. Get JMAP session
	sessionReq := map[string]any{
		"method": "GET",
		"url":    jmapHost + "session",
		"headers": map[string]string{
			"Authorization": authHeader,
		},
		"body": "",
	}
	var sessionResp struct {
		Status int               `json:"status"`
		Body   json.RawMessage   `json:"body"`
	}
	if err := ask(leafenRelay, sessionReq, &sessionResp); err != nil {
		if ref, ok := err.(*hostRefusal); ok {
			return fail(ref.Message)
		}
		return fail(err.Error())
	}
	if sessionResp.Status >= 400 {
		return fail(fmt.Sprintf("JMAP session failed: HTTP %d", sessionResp.Status))
	}

	var session struct {
		PrimaryURLs  struct{ Upload string `json:"upload"` } `json:"primaryUrls"`
		Accounts     map[string]struct{ Name string `json:"name"` } `json:"accounts"`
		Username     string                        `json:"username"`
	}
	if err := json.Unmarshal(sessionResp.Body, &session); err != nil {
		return fail("could not read JMAP session")
	}

	if len(session.Accounts) == 0 {
		return fail("no JMAP accounts found")
	}

	// Pick the first account
	var accountID string
	for id := range session.Accounts {
		accountID = id
		break
	}

	// 2. Get mailboxes
	getMailboxesReq := map[string]any{
		"method": "POST",
		"url":    jmapHost,
		"headers": map[string]string{
			"Authorization": authHeader,
			"Content-Type":  "application/json",
		},
		"body": `{"using":["urn:ietf:params:jmap:core"],"methodCalls":[["Mailbox/get",{"accountId":"` + accountID + `"},"0"]]}`,
	}
	var mbResp struct {
		Status int `json:"status"`
	}
	if err := ask(leafenRelay, getMailboxesReq, &mbResp); err != nil {
		if ref, ok := err.(*hostRefusal); ok {
			return fail(ref.Message)
		}
		return fail(err.Error())
	}
	if mbResp.Status >= 400 {
		return fail(fmt.Sprintf("JMAP Mailbox/get failed: HTTP %d", mbResp.Status))
	}

	// 3. Get messages from inbox (with blob support for attachments)
	getMessagesReq := map[string]any{
		"method": "POST",
		"url":    jmapHost,
		"headers": map[string]string{
			"Authorization": authHeader,
			"Content-Type":  "application/json",
		},
		"body": `{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:mail","urn:ietf:params:jmap:blob"],"methodCalls":[["Email/get",{"accountId":"` + accountID + `","filter":{"inInbox":true},"limit":50,"bodyValues":true},"0"]]}`,
	}
	var msgResp struct {
		Status int               `json:"status"`
		Body   json.RawMessage   `json:"body"`
	}
	if err := ask(leafenRelay, getMessagesReq, &msgResp); err != nil {
		if ref, ok := err.(*hostRefusal); ok {
			return fail(ref.Message)
		}
		return fail(err.Error())
	}
	if msgResp.Status >= 400 {
		return fail(fmt.Sprintf("JMAP Email/get failed: HTTP %d", msgResp.Status))
	}

	// Parse the JMAP response
	var jmapResp struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
		SessionID       string              `json:"sessionId"`
	}
	if err := json.Unmarshal(msgResp.Body, &jmapResp); err != nil {
		return fail("could not parse JMAP response")
	}

	if len(jmapResp.MethodResponses) < 1 {
		return fail("empty JMAP method response")
	}

	// First response: [methodName, args, callId]
	var emailGetResp struct {
		AccountID string `json:"accountId"`
		State     string `json:"state"`
		Created   []struct {
			ID    string          `json:"id"`
			Email json.RawMessage `json:"email"`
		} `json:"created"`
		NotFound []string `json:"notFound"`
	}
	if err := json.Unmarshal(jmapResp.MethodResponses[0][1], &emailGetResp); err != nil {
		return fail("could not parse Email/get response")
	}

	saved := 0
	attachmentsSaved := 0

	for _, created := range emailGetResp.Created {
		var email struct {
			ID            string `json:"id"`
			Subject       string `json:"subject"`
			ReceivedAt    string `json:"receivedAt"`
			From          []struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"from"`
			To          []struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"to"`
			BodyValues  map[string]struct {
				Type      string `json:"type"`
				Charset   string `json:"charset"`
				Value     string `json:"value"`
				IsEncoding bool   `json:"isEncoding"`
			} `json:"bodyValues"`
			BodyStructure struct {
				Type      string `json:"type"`
				SubType   string `json:"subType"`
				Charset   string `json:"charset"`
				Value     string `json:"value"`
				PartID    string `json:"partId"`
				Size      int    `json:"size"`
				BlobID    string `json:"blobId"`
				Name      string `json:"name"`
				Disposition string `json:"disposition"`
				Language  string `json:"language"`
				Location  string `json:"location"`
				Parts     []struct {
					PartID   string `json:"partId"`
					BlobID   string `json:"blobId"`
					Type     string `json:"type"`
					SubType  string `json:"subType"`
					Charset  string `json:"charset"`
					Value    string `json:"value"`
					Size     int    `json:"size"`
					Name     string `json:"name"`
					Disposition string `json:"disposition"`
					Language string `json:"language"`
					Location string `json:"location"`
				} `json:"parts"`
			} `json:"bodyStructure"`
		}
		if err := json.Unmarshal(created.Email, &email); err != nil {
			log.Printf("could not parse email %s: %v", created.ID, err)
			continue
		}

		// Extract subject
		subject := email.Subject

		// Extract body text
		bodyText := ""
		if email.BodyStructure.Value != "" {
			bodyText = email.BodyStructure.Value
		} else if email.BodyValues != nil {
			for _, bv := range email.BodyValues {
				if bv.Value != "" {
					bodyText = bv.Value
					break
				}
			}
		}

		// Extract from
		fromAddr := ""
		if len(email.From) > 0 {
			if email.From[0].Name != "" {
				fromAddr = email.From[0].Name + " <" + email.From[0].Email + ">"
			} else {
				fromAddr = email.From[0].Email
			}
		}

		// Extract to
		toAddr := ""
		if len(email.To) > 0 {
			if email.To[0].Name != "" {
				toAddr = email.To[0].Name + " <" + email.To[0].Email + ">"
			} else {
				toAddr = email.To[0].Email
			}
		}

		receivedAt := email.ReceivedAt
		if receivedAt == "" {
			receivedAt = email.ID // fallback
		}

		// Store message
		var msgID int64
		preview := makePreview(bodyText)
		err := exec("INSERT OR IGNORE INTO messages (id, subject, body, body_text, body_html, preview, from_addr, to_addr, received_at, uid, protocol, account_key, folder, is_read, has_attachments) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'jmap', ?, 'Inbox', 0, 0)",
			email.ID, subject, bodyText, bodyText, "", preview, fromAddr, toAddr, receivedAt, email.ID, accountKey)
		if err != nil {
			log.Printf("could not store message %s: %v", email.ID, err)
			continue
		}
		msgID = mustAtoi64(email.ID)

		// Handle attachments from bodyStructure
		msgAttachments := 0
		if email.BodyStructure.Type == "multipart" && len(email.BodyStructure.Parts) > 0 {
			for _, part := range email.BodyStructure.Parts {
				if part.Disposition == "attachment" && part.BlobID != "" {
					// Fetch the blob from JMAP
					fileID, err := saveJMapBlob(jmapHost, accountID, part.BlobID, part.Name, part.Type, authHeader)
					if err != nil {
						log.Printf("could not save attachment %s: %v", part.Name, err)
						continue
					}
					if fileID != "" {
						err = exec("INSERT INTO attachments (message_id, name, mime_type, size, file_id) VALUES (?, ?, ?, ?, ?)",
							msgID, part.Name, part.Type, part.Size, fileID)
						if err != nil {
							log.Printf("could not store attachment %s: %v", part.Name, err)
						} else {
							attachmentsSaved++
							msgAttachments++
						}
					}
				}
			}
		}
		if msgAttachments > 0 {
			_ = exec("UPDATE messages SET has_attachments = 1 WHERE id = ?", email.ID)
		}
		saved++
	}

	return output(map[string]any{
		"synced":           fmt.Sprintf("saved %d messages, %d attachments", saved, attachmentsSaved),
		"protocol":         "jmap",
		"account":          accountID,
		"accountKey":       accountKey,
		"messagesSaved":    saved,
		"attachmentsSaved": attachmentsSaved,
	})
}

// saveJMapBlob fetches a blob from JMAP and stores it in the app's drive.
func saveJMapBlob(jmapHost, accountID, blobID, name, mimeType, authHeader string) (string, error) {
	// 1. Get the blob data
	blobReq := map[string]any{
		"method": "POST",
		"url":    jmapHost,
		"headers": map[string]string{
			"Authorization": authHeader,
			"Content-Type":  "application/json",
		},
		"body": fmt.Sprintf(`{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:blob"],"methodCalls":[["Blob/get",{"accountId":"%s","blobIds":["%s"]},"0"]]}`, accountID, blobID),
	}
	var blobResp struct {
		Status int               `json:"status"`
		Body   json.RawMessage   `json:"body"`
	}
	if err := ask(leafenRelay, blobReq, &blobResp); err != nil {
		return "", err
	}
	if blobResp.Status >= 400 {
		return "", fmt.Errorf("JMAP Blob/get failed: HTTP %d", blobResp.Status)
	}

	var blobGetResp struct {
		AccountID string `json:"accountId"`
		State     string `json:"state"`
		Blob      map[string]struct {
			ID     string `json:"id"`
			Type   string `json:"type"`
			Size   int    `json:"size"`
			Name   string `json:"name"`
			Value  string `json:"value"` // base64 encoded
		} `json:"blob"`
		NotFound []string `json:"notFound"`
	}
	if err := json.Unmarshal(blobResp.Body, &blobGetResp); err != nil {
		return "", err
	}

	blobData, ok := blobGetResp.Blob[blobID]
	if !ok {
		return "", fmt.Errorf("blob %s not found in response", blobID)
	}

	// Decode base64
	fileBytes, err := base64.StdEncoding.DecodeString(blobData.Value)
	if err != nil {
		fileBytes = []byte(blobData.Value)
	}

	// 2. Store in app's drive
	placeID, err := filePlace("mail-attachments", "")
	if err != nil {
		return "", err
	}

	fileID, err := filePut(name, mimeType, placeID, fileBytes)
	if err != nil {
		return "", err
	}

	return fileID, nil
}

// jmapsendAction sends a mail through JMAP (mail/submit).
// Supports OAuth bearer token and attachments via file IDs.
// Stores the sent mail in the app's database.
//go:wasmexport jmapsend
func jmapsendAction() int32 {
	told := readTold()
	if told.Person == nil {
		return fail("jmapsend is for a person only")
	}

	type input struct {
		To         string   `json:"to"`
		Subject    string   `json:"subject"`
		Body       string   `json:"body"`
		Files      []string `json:"files"`
		AccountKey string   `json:"accountKey"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.To == "" {
		return fail("a mail needs a recipient")
	}

	accountKey := in.AccountKey
	if accountKey == "" {
		accountKey = defaultAccountKey
	}

	acc, err := getAccountByKey(told.Person.ID, accountKey)
	if err != nil {
		return fail("account not found: " + accountKey)
	}
	if acc.Status == "pending" {
		return fail("Dieses Konto wartet noch auf Freigabe durch einen Admin.")
	}

	jmapHost := jmapHostForAccount(acc)
	authHeader := authHeaderFor(accountKey)

	// Build JMAP mail/submit request
	bodyEscaped := strings.ReplaceAll(in.Body, "\"", "\\\"")
	subjectEscaped := strings.ReplaceAll(in.Subject, "\"", "\\\"")
	toEscaped := strings.ReplaceAll(in.To, "\"", "\\\"")

	submitReq := map[string]any{
		"method": "POST",
		"url":    jmapHost,
		"headers": map[string]string{
			"Authorization": authHeader,
			"Content-Type":  "application/json",
		},
		"body": fmt.Sprintf(`{"using":["urn:ietf:params:jmap:core","urn:ietf:params:jmap:mail"],"methodCalls":[["Email/submit",{"accountId":"","createMessageIds":{"m1":"m1"},"ifInBox":false,"messageId":"m1","keywords":{},"mailboxes":{"Sent":true},"bodyValues":{},"bodyStructure":{"type":"text","subtype":"plain","charset":"utf-8","value":"%s"}}]],"created":{"m1":{"email":{"from":[{"name":"","email":""}},"to":[{"name":"","email":"%s"}],"subject":"%s","body":{"type":"text","subtype":"plain","charset":"utf-8","value":"%s"}}}}]}`, bodyEscaped, toEscaped, subjectEscaped, bodyEscaped),
	}
	var resp struct {
		Status int               `json:"status"`
		Body   json.RawMessage   `json:"body"`
	}
	if err := ask(leafenRelay, submitReq, &resp); err != nil {
		if ref, ok := err.(*hostRefusal); ok {
			return fail(ref.Message)
		}
		return fail(err.Error())
	}
	if resp.Status >= 400 {
		return fail(fmt.Sprintf("JMAP submit failed: HTTP %d", resp.Status))
	}

	// Parse the response to get the created message ID
	var submitResp struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
	}
	if err := json.Unmarshal(resp.Body, &submitResp); err == nil {
		if len(submitResp.MethodResponses) > 0 {
			var createdResp struct {
				Created map[string]struct {
					ID string `json:"id"`
				} `json:"created"`
			}
			if err := json.Unmarshal(submitResp.MethodResponses[0][1], &createdResp); err == nil {
				if msg, ok := createdResp.Created["m1"]; ok && msg.ID != "" {
					// Store the sent mail in our database
					preview := makePreview(in.Body)
					hasAtt := 0
					if len(in.Files) > 0 {
						hasAtt = 1
					}
					err := exec("INSERT INTO messages (id, subject, body, body_text, body_html, preview, from_addr, to_addr, received_at, uid, protocol, folder, account_key, is_read, has_attachments) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'jmap', 'Sent', ?, 1, ?)",
						msg.ID, in.Subject, in.Body, in.Body, "", preview, told.Person.ID, in.To, told.Now, msg.ID, accountKey, hasAtt)
					if err != nil {
						log.Printf("could not store sent jmap mail: %v", err)
					}
					return output(map[string]any{"ok": "jmap mail sent", "id": msg.ID, "accountKey": accountKey})
				}
			}
		}
	}

	return output(map[string]string{"ok": "jmap mail sent", "accountKey": accountKey})
}

// readAction lists messages from the app's own database, optionally filtered by account.
//go:wasmexport read
func readAction() int32 {
	told := readTold()

	type input struct {
		AccountKey string `json:"accountKey"`
		Folder     string `json:"folder"`
		Limit      int    `json:"limit"`
	}
	var in input
	_ = json.Unmarshal(told.Input, &in)

	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}

	type msg struct {
		ID             string `json:"id"`
		Subject        string `json:"subject"`
		From           string `json:"from"`
		To             string `json:"to"`
		Received       string `json:"received"`
		Protocol       string `json:"protocol"`
		AccountKey     string `json:"accountKey"`
		Folder         string `json:"folder"`
		Preview        string `json:"preview"`
		IsRead         bool   `json:"isRead"`
		HasAttachments bool   `json:"hasAttachments"`
	}

	query := "SELECT id, subject, from_addr, to_addr, received_at, protocol, account_key, folder, preview, is_read, has_attachments FROM messages"
	var args []any
	var where []string

	accountKey := in.AccountKey
	if accountKey != "" && accountKey != "all" {
		where = append(where, "account_key = ?")
		args = append(args, accountKey)
	}
	if in.Folder != "" && in.Folder != "all" {
		where = append(where, "folder = ?")
		args = append(args, in.Folder)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY received_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := rows(query, args...)
	if err != nil {
		return fail(err.Error())
	}
	var out []msg
	for _, r := range rows {
		if len(r) < 11 {
			continue
		}
		out = append(out, msg{
			ID:             col(r[0]),
			Subject:        col(r[1]),
			From:           col(r[2]),
			To:             col(r[3]),
			Received:       col(r[4]),
			Protocol:       col(r[5]),
			AccountKey:     col(r[6]),
			Folder:         col(r[7]),
			Preview:        col(r[8]),
			IsRead:         mustAtoi(col(r[9])) == 1,
			HasAttachments: mustAtoi(col(r[10])) == 1,
		})
	}
	return output(map[string]any{"messages": out, "accountKey": accountKey, "folder": in.Folder})
}

// readMessageAction returns a single message with full body and attachments.
//go:wasmexport readmessage
func readMessageAction() int32 {
	type input struct {
		MessageID string `json:"messageId"`
	}
	var in input
	if err := json.Unmarshal(readTold().Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.MessageID == "" {
		return fail("messageId is required")
	}

	msgRows, err := rows("SELECT id, subject, body, body_text, body_html, from_addr, to_addr, received_at, protocol, account_key, folder, preview, is_read, has_attachments FROM messages WHERE id = ? LIMIT 1", in.MessageID)
	if err != nil {
		return fail(err.Error())
	}
	if len(msgRows) == 0 {
		return fail("message not found")
	}
	r := msgRows[0]
	if len(r) < 14 {
		return fail("message record is incomplete")
	}

	// Mark as read
	_ = exec("UPDATE messages SET is_read = 1 WHERE id = ?", in.MessageID)

	type att struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		MimeType string `json:"mimeType"`
		Size     int    `json:"size"`
		FileID   string `json:"fileId"`
	}
	attRows, err := rows("SELECT id, name, mime_type, size, file_id FROM attachments WHERE message_id = ?", in.MessageID)
	if err != nil {
		return fail(err.Error())
	}
	var atts []att
	for _, a := range attRows {
		if len(a) < 5 {
			continue
		}
		atts = append(atts, att{
			ID:       string(a[0]),
			Name:     string(a[1]),
			MimeType: string(a[2]),
			Size:     mustAtoi(string(a[3])),
			FileID:   string(a[4]),
		})
	}

	return output(map[string]any{
		"message": map[string]any{
			"id":             col(r[0]),
			"subject":        col(r[1]),
			"body":           col(r[2]),
			"bodyText":       col(r[3]),
			"bodyHtml":       col(r[4]),
			"from":           col(r[5]),
			"to":             col(r[6]),
			"received":       col(r[7]),
			"protocol":       col(r[8]),
			"accountKey":     col(r[9]),
			"folder":         col(r[10]),
			"preview":        col(r[11]),
			"isRead":         mustAtoi(col(r[12])) == 1,
			"hasAttachments": mustAtoi(col(r[13])) == 1,
		},
		"attachments": atts,
	})
}

// readAttachmentsAction lists attachments for a message.
//go:wasmexport readattachments
func readAttachmentsAction() int32 {
	type att struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		MimeType string `json:"mimeType"`
		Size     int    `json:"size"`
		FileID   string `json:"fileId"`
	}

	type input struct {
		MessageID string `json:"messageId"`
	}
	var in input
	if err := json.Unmarshal(readTold().Input, &in); err != nil {
		return fail("the input isn't JSON")
	}

	rows, err := rows("SELECT id, name, mime_type, size, file_id FROM attachments WHERE message_id = ?", in.MessageID)
	if err != nil {
		return fail(err.Error())
	}
	var out []att
	for _, r := range rows {
		if len(r) < 5 {
			continue
		}
		out = append(out, att{
			ID:       col(r[0]),
			Name:     col(r[1]),
			MimeType: col(r[2]),
			Size:     mustAtoi(col(r[3])),
			FileID:   col(r[4]),
		})
	}
	return output(map[string]any{"attachments": out})
}

// listFoldersAction lists mail folders for one account or all accounts.
//go:wasmexport listfolders
func listFoldersAction() int32 {
	type input struct {
		AccountKey string `json:"accountKey"`
	}
	var in input
	_ = json.Unmarshal(readTold().Input, &in)

	type folder struct {
		AccountKey string `json:"accountKey"`
		Name       string `json:"name"`
		Type       string `json:"type"`
		Count      int    `json:"count"`
		Unread     int    `json:"unread"`
	}

	query := "SELECT account_key, folder, COUNT(*), SUM(CASE WHEN is_read = 0 THEN 1 ELSE 0 END) FROM messages"
	var args []any
	if in.AccountKey != "" && in.AccountKey != "all" {
		query += " WHERE account_key = ?"
		args = append(args, in.AccountKey)
	}
	query += " GROUP BY account_key, folder ORDER BY folder"

	rows, err := rows(query, args...)
	if err != nil {
		return fail(err.Error())
	}

	var out []folder
	seen := map[string]bool{}
	for _, r := range rows {
		if len(r) < 4 {
			continue
		}
		name := col(r[1])
		if name == "" {
			name = "Inbox"
		}
		f := folder{
			AccountKey: col(r[0]),
			Name:       name,
			Type:       folderType(name),
			Count:      mustAtoi(col(r[2])),
			Unread:     mustAtoi(col(r[3])),
		}
		key := f.AccountKey + "\x00" + f.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}

	// Ensure Inbox exists even if empty
	if len(out) == 0 {
		out = append(out, folder{AccountKey: in.AccountKey, Name: "Inbox", Type: "inbox", Count: 0, Unread: 0})
	}

	return output(map[string]any{"folders": out, "accountKey": in.AccountKey})
}

// folderType maps common folder names to a unified type.
func folderType(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "inbox", "posteingang":
		return "inbox"
	case "sent", "sent mail", "sent items", "gesendet", "gesendete objekte":
		return "sent"
	case "drafts", "draft", "entwürfe":
		return "drafts"
	case "trash", "deleted", "deleted items", "papierkorb", "gelöschte elemente":
		return "trash"
	case "spam", "junk", "junk e-mail", "spamverdacht":
		return "spam"
	case "archive", "archiv":
		return "archive"
	default:
		return "custom"
	}
}

// listAccountsAction lists all mail accounts for the current person.
//go:wasmexport listaccounts
func listAccountsAction() int32 {
	told := readTold()

	type acc struct {
		CredentialKey string `json:"credentialKey"`
		DisplayName   string `json:"displayName"`
		EmailAddress  string `json:"emailAddress"`
		IsDefault     bool   `json:"isDefault"`
		Protocol      string `json:"protocol"`
		ImapHost      string `json:"imapHost"`
		ImapPort      int    `json:"imapPort"`
		SmtpHost      string `json:"smtpHost"`
		SmtpPort      int    `json:"smtpPort"`
		JmapHost      string `json:"jmapHost"`
		UseOAuth      bool   `json:"useOAuth"`
		Status        string `json:"status"`
	}

	rows, err := rows("SELECT credential_key, display_name, email_address, is_default, protocol, imap_host, imap_port, smtp_host, smtp_port, jmap_host, use_oauth, status FROM mail_accounts WHERE person_id = ? ORDER BY is_default DESC, display_name", told.Person.ID)
	if err != nil {
		return fail(err.Error())
	}
	var out []acc
	for _, r := range rows {
		if len(r) < 11 {
			continue
		}
		status := "approved"
		if len(r) > 11 {
			status = col(r[11])
			if status == "" { status = "approved" }
		}
		out = append(out, acc{
			CredentialKey: col(r[0]),
			DisplayName:   col(r[1]),
			EmailAddress:  col(r[2]),
			IsDefault:     mustAtoi(col(r[3])) == 1,
			Protocol:      col(r[4]),
			ImapHost:      col(r[5]),
			ImapPort:      mustAtoi(col(r[6])),
			SmtpHost:      col(r[7]),
			SmtpPort:      mustAtoi(col(r[8])),
			JmapHost:      col(r[9]),
			UseOAuth:      mustAtoi(col(r[10])) == 1,
			Status:        status,
		})
	}
	return output(map[string]any{"accounts": out})
}

// addAccountAction registers a new mail account for the current person.
//go:wasmexport addaccount
func addAccountAction() int32 {
	told := readTold()

	type input struct {
		CredentialKey string `json:"credentialKey"`
		DisplayName   string `json:"displayName"`
		EmailAddress  string `json:"emailAddress"`
		Protocol      string `json:"protocol"`
		ImapHost      string `json:"imapHost"`
		ImapPort      int    `json:"imapPort"`
		SmtpHost      string `json:"smtpHost"`
		SmtpPort      int    `json:"smtpPort"`
		JmapHost      string `json:"jmapHost"`
		UseOAuth      bool   `json:"useOAuth"`
		SetDefault    bool   `json:"setDefault"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.CredentialKey == "" {
		return fail("credentialKey is required")
	}
	if in.DisplayName == "" {
		in.DisplayName = in.CredentialKey
	}
	if in.Protocol == "" {
		in.Protocol = "imap"
	}

	// If setDefault, unset all other defaults first
	if in.SetDefault {
		err := exec("UPDATE mail_accounts SET is_default = 0 WHERE person_id = ?", told.Person.ID)
		if err != nil {
			return fail("could not update defaults: " + err.Error())
		}
	}

	// Check if this is the first account (make it default by default)
	var count int
	cntRows, err := rows("SELECT COUNT(*) FROM mail_accounts WHERE person_id = ?", told.Person.ID)
	if err != nil {
		return fail("could not count accounts: " + err.Error())
	}
	if len(cntRows) > 0 && len(cntRows[0]) > 0 {
		count = mustAtoi(string(cntRows[0][0]))
	}
	if count == 0 {
		in.SetDefault = true
	}

	now := told.Now
	if now == "" {
		now = "2026-01-01T00:00:00Z"
	}

	isDefault := 0
	if in.SetDefault {
		isDefault = 1
	}

	useOAuth := 0
	if in.UseOAuth {
		useOAuth = 1
	}

	err = exec("INSERT INTO mail_accounts (person_id, credential_key, display_name, email_address, is_default, protocol, imap_host, imap_port, smtp_host, smtp_port, jmap_host, use_oauth, created_at, status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		told.Person.ID, in.CredentialKey, in.DisplayName, in.EmailAddress, isDefault, in.Protocol, in.ImapHost, in.ImapPort, in.SmtpHost, in.SmtpPort, in.JmapHost, useOAuth, now, "pending")
	if err != nil {
		return fail("could not add account: " + err.Error())
	}

	// Create an admin task for the new external connection
	hostInfo := in.ImapHost
	if in.Protocol == "jmap" {
		hostInfo = in.JmapHost
	}
	addTask("connection_request", "Neue Mail-Verbindung prüfen: "+in.DisplayName, "Benutzer hat eine neue Verbindung angelegt.\nKonto: "+in.DisplayName+"\nE-Mail: "+in.EmailAddress+"\nProtokoll: "+in.Protocol+"\nServer: "+hostInfo+"\nBitte prüfen und freigeben.", in.CredentialKey, told.Person.ID)
	notifyPerson("Mudwagon: Verbindung angelegt", "Die Verbindung \""+in.DisplayName+"\" wurde angelegt. Falls eine Freigabe nötig ist, wurde eine Aufgabe für die Admins erstellt.")

	return output(map[string]any{"ok": "account added", "credentialKey": in.CredentialKey, "isDefault": isDefault == 1})
}

// updateAccountAction updates an existing mail account for the current person.
//go:wasmexport updateaccount
func updateAccountAction() int32 {
	told := readTold()

	type input struct {
		CredentialKey string `json:"credentialKey"`
		DisplayName   string `json:"displayName"`
		EmailAddress  string `json:"emailAddress"`
		Protocol      string `json:"protocol"`
		ImapHost      string `json:"imapHost"`
		ImapPort      int    `json:"imapPort"`
		SmtpHost      string `json:"smtpHost"`
		SmtpPort      int    `json:"smtpPort"`
		JmapHost      string `json:"jmapHost"`
		UseOAuth      bool   `json:"useOAuth"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.CredentialKey == "" {
		return fail("credentialKey is required")
	}
	if in.DisplayName == "" {
		in.DisplayName = in.CredentialKey
	}
	if in.Protocol == "" {
		in.Protocol = "imap"
	}
	useOAuth := 0
	if in.UseOAuth {
		useOAuth = 1
	}

	err := exec("UPDATE mail_accounts SET display_name = ?, email_address = ?, protocol = ?, imap_host = ?, imap_port = ?, smtp_host = ?, smtp_port = ?, jmap_host = ?, use_oauth = ?, status = 'pending' WHERE person_id = ? AND credential_key = ?",
		in.DisplayName, in.EmailAddress, in.Protocol, in.ImapHost, in.ImapPort, in.SmtpHost, in.SmtpPort, in.JmapHost, useOAuth, told.Person.ID, in.CredentialKey)
	if err != nil {
		return fail("could not update account: " + err.Error())
	}
	hostInfo := in.ImapHost
	if in.Protocol == "jmap" {
		hostInfo = in.JmapHost
	}
	addTask("connection_request", "Mail-Verbindung geändert: "+in.DisplayName, "Benutzer hat eine Verbindung geändert.\nKonto: "+in.DisplayName+"\nE-Mail: "+in.EmailAddress+"\nProtokoll: "+in.Protocol+"\nServer: "+hostInfo+"\nBitte prüfen und freigeben.", in.CredentialKey, told.Person.ID)
	notifyPerson("Mudwagon: Verbindung wartet auf Freigabe", "Die Verbindung \""+in.DisplayName+"\" wurde geändert und wartet auf Freigabe.")
	return output(map[string]any{"ok": "account updated", "credentialKey": in.CredentialKey, "status": "pending"})
}

// setDefaultAccountAction sets the default mail account for the current person.
//go:wasmexport setdefaultaccount
func setDefaultAccountAction() int32 {
	told := readTold()

	type input struct {
		CredentialKey string `json:"credentialKey"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.CredentialKey == "" {
		return fail("credentialKey is required")
	}

	// Unset all defaults first
	err := exec("UPDATE mail_accounts SET is_default = 0 WHERE person_id = ?", told.Person.ID)
	if err != nil {
		return fail("could not update defaults: " + err.Error())
	}

	// Set the new default
	err = exec("UPDATE mail_accounts SET is_default = 1 WHERE person_id = ? AND credential_key = ?", told.Person.ID, in.CredentialKey)
	if err != nil {
		return fail("could not set default: " + err.Error())
	}

	return output(map[string]any{"ok": "default set", "credentialKey": in.CredentialKey})
}

// removeAccountAction removes a mail account for the current person.
//go:wasmexport removeaccount
func removeAccountAction() int32 {
	told := readTold()

	type input struct {
		CredentialKey string `json:"credentialKey"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.CredentialKey == "" {
		return fail("credentialKey is required")
	}

	// Delete the account
	err := exec("DELETE FROM mail_accounts WHERE person_id = ? AND credential_key = ?", told.Person.ID, in.CredentialKey)
	if err != nil {
		return fail("could not remove account: " + err.Error())
	}

	// If removing the default, set another as default
	wasDefault := false
	defRows, err := rows("SELECT is_default FROM mail_accounts WHERE person_id = ? AND credential_key = ?", told.Person.ID, in.CredentialKey)
	if err == nil && len(defRows) > 0 && len(defRows[0]) > 0 {
		wasDefault = mustAtoi(string(defRows[0][0])) == 1
	}
	if wasDefault {
		firstRows, err := rows("SELECT credential_key FROM mail_accounts WHERE person_id = ? ORDER BY created_at LIMIT 1", told.Person.ID)
		if err == nil && len(firstRows) > 0 && len(firstRows[0]) > 0 {
			exec("UPDATE mail_accounts SET is_default = 1 WHERE person_id = ? AND credential_key = ?", told.Person.ID, string(firstRows[0][0]))
		}
	}

	return output(map[string]any{"ok": "account removed", "credentialKey": in.CredentialKey})
}

func addTask(kind, title, detail, accountKey, personID string) {
	now := toldNow()
	if now == "" {
		now = "2027-01-01T00:00:00Z"
	}
	_ = exec("INSERT INTO tasks (kind, status, title, detail, account_key, person_id, created_at, resolved_at) VALUES (?, 'open', ?, ?, ?, ?, ?, '')",
		kind, title, detail, accountKey, personID, now)
	// Best effort: also write to the Leafen task database
	leafenTaskCreate(kind, title, detail, accountKey, now)
}

func leafenTaskCreate(kind, title, detail, accountKey, now string) {
	told := readTold()
	if len(told.Organizations) == 0 {
		return
	}
	org := told.Organizations[0].ID

	// 1) Get app-data mapping
	appData, err := callAsApp(org, "GET", "/api/leafen/v1/app-data", nil)
	if err != nil || appData.Status != 200 {
		return
	}
	var data struct {
		Tables map[string]struct {
			DataSourceID string `json:"dataSourceId"`
			DatabaseID   string `json:"databaseId"`
			Columns      []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"columns"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(appData.Body, &data); err != nil {
		return
	}
	table, ok := data.Tables["requests"]
	if !ok || table.DataSourceID == "" || table.DatabaseID == "" {
		return
	}

	kindName := "Verbindung prüfen"
	if kind == "error" {
		kindName = "Fehler"
	}
	// 2) Create row via content-graph mutation
	body := map[string]any{
		"mutations": []any{
			map[string]any{
				"op":           "upsertRow",
				"databaseId":   table.DatabaseID,
				"dataSourceId": table.DataSourceID,
				"values": map[string]any{
					"Anfrage":     map[string]any{"type": "title", "value": title},
					"Art":         map[string]any{"type": "select", "value": kindName},
					"Status":      map[string]any{"type": "select", "value": "Offen"},
					"Konto":       map[string]any{"type": "rich_text", "value": accountKey},
					"Details":     map[string]any{"type": "rich_text", "value": detail},
					"Erstellt am": map[string]any{"type": "date", "value": map[string]any{"start": now}},
				},
			},
		},
	}
	_, _ = callAsApp(org, "POST", "/api/leafen/v1/pages/"+table.DatabaseID+"/content-graph/mutations", body)
}

func notifyPerson(title, text string) {
	// best effort: notify the current person
	_, _ = noticeSelf(title, text, "")
}

func notifyErrorToPerson(where, errMsg, accountKey string) {
	title := "Mudwagon: Fehler bei " + where
	text := errMsg
	if accountKey != "" {
		text = "Konto: " + accountKey + "\n" + errMsg
	}
	notifyPerson(title, text)
	addTask("error", title, text, accountKey, personIDOrEmpty())
}

func personIDOrEmpty() string {
	told := readTold()
	if told.Person != nil {
		return told.Person.ID
	}
	return ""
}

// listTasksAction lists open tasks for admins (or own tasks).
//go:wasmexport listtasks
func listTasksAction() int32 {
	told := readTold()
	type task struct {
		ID         int    `json:"id"`
		Kind       string `json:"kind"`
		Status     string `json:"status"`
		Title      string `json:"title"`
		Detail     string `json:"detail"`
		AccountKey string `json:"accountKey"`
		PersonID   string `json:"personId"`
		CreatedAt  string `json:"createdAt"`
		ResolvedAt string `json:"resolvedAt"`
	}
	rset, err := rows("SELECT id, kind, status, title, detail, account_key, person_id, created_at, resolved_at FROM tasks ORDER BY status ASC, id DESC LIMIT 100")
	if err != nil {
		return fail(err.Error())
	}
	out := []task{}
	for _, r := range rset {
		if len(r) < 9 {
			continue
		}
		out = append(out, task{
			ID:         mustAtoi(col(r[0])),
			Kind:       col(r[1]),
			Status:     col(r[2]),
			Title:      col(r[3]),
			Detail:     col(r[4]),
			AccountKey: col(r[5]),
			PersonID:   col(r[6]),
			CreatedAt:  col(r[7]),
			ResolvedAt: col(r[8]),
		})
	}
	canManage := told.Person != nil && told.Person.Manages
	return output(map[string]any{"tasks": out, "canManage": canManage})
}

// approveAccountAction approves a pending mail account connection (admin only).
//go:wasmexport approveaccount
func approveAccountAction() int32 {
	told := readTold()
	if told.Person == nil || !told.Person.Manages {
		return fail("only admins can approve accounts")
	}
	type input struct {
		CredentialKey string `json:"credentialKey"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	if in.CredentialKey == "" {
		return fail("credentialKey is required")
	}
	if err := exec("UPDATE mail_accounts SET status = 'approved' WHERE credential_key = ?", in.CredentialKey); err != nil {
		return fail(err.Error())
	}
	now := toldNow()
	if now == "" { now = "2027-01-01T00:00:00Z" }
	_ = exec("UPDATE tasks SET status = 'done', resolved_at = ? WHERE account_key = ? AND kind = 'connection_request' AND status = 'open'", now, in.CredentialKey)
	return output(map[string]any{"ok": true, "credentialKey": in.CredentialKey, "status": "approved"})
}

// resolveTaskAction marks a task as done (admin only).
//go:wasmexport resolvetask
func resolveTaskAction() int32 {
	told := readTold()
	if told.Person == nil || !told.Person.Manages {
		return fail("only admins can resolve tasks")
	}
	type input struct {
		ID int `json:"id"`
	}
	var in input
	if err := json.Unmarshal(told.Input, &in); err != nil {
		return fail("the input isn't JSON")
	}
	now := toldNow()
	if now == "" {
		now = "2027-01-01T00:00:00Z"
	}
	// if it's a connection request, approve the account too
	_ = exec("UPDATE mail_accounts SET status = 'approved' WHERE credential_key IN (SELECT account_key FROM tasks WHERE id = ? AND kind = 'connection_request')", in.ID)
	if err := exec("UPDATE tasks SET status = 'done', resolved_at = ? WHERE id = ?", now, in.ID); err != nil {
		return fail(err.Error())
	}
	return output(map[string]any{"ok": true, "id": in.ID})
}

// settingsAction reports what the app can do.
//go:wasmexport settings
func settingsAction() int32 {
	told := readTold()
	return output(map[string]any{
		"canMail":     told.Can["network.mail"],
		"canRelay":    told.Can["network.relay"],
		"canOAuth":    told.Can["network.oauth"],
		"person":      told.Person,
		"language":    told.Language,
	})
}

// toldPersonName returns the display name of the person from readTold.
func toldPersonName(personID string) string {
	told := readTold()
	if told.Person != nil && told.Person.Name != "" {
		return told.Person.Name
	}
	return personID
}

// toldNow returns the current time from readTold.
func toldNow() string {
	told := readTold()
	return told.Now
}

// imapReadTagged reads from the IMAP socket until the tagged response for the given tag arrives.
func imapReadTagged(socket int, tag string) (string, error) {
	var buf strings.Builder
	for {
		line, err := imapReadLine(socket)
		if err != nil {
			return "", err
		}
		buf.WriteString(line)
		buf.WriteString("\n")
		if strings.HasPrefix(line, tag+" ") || strings.HasPrefix(line, tag+" OK") || strings.HasPrefix(line, tag+" NO") || strings.HasPrefix(line, tag+" BAD") {
			break
		}
	}
	return buf.String(), nil
}

// imapReadLine reads a single line from the IMAP socket (up to CRLF).
func imapReadLine(socket int) (string, error) {
	var buf strings.Builder
	for {
		data, closed, err := socketRead(socket, 1024, 10000)
		if err != nil {
			return "", err
		}
		if closed {
			return buf.String(), nil
		}
		for _, b := range data {
			if b == '\n' {
				return strings.TrimRight(buf.String(), "\r"), nil
			}
			if b != '\r' {
				buf.WriteByte(b)
			}
		}
	}
}

// extractIMAPBody extracts the RFC822 body from an IMAP FETCH response.
func extractIMAPBody(response string) string {
	idx := strings.Index(response, "{")
	if idx < 0 {
		return ""
	}
	endIdx := strings.Index(response[idx:], "}")
	if endIdx < 0 {
		return ""
	}
	endIdx += idx
	sizeStr := response[idx+1 : endIdx]
	size := atoi(sizeStr)
	if size <= 0 {
		return ""
	}
	bodyStart := strings.Index(response[endIdx:], "\r\n")
	if bodyStart < 0 {
		return ""
	}
	bodyStart += endIdx + 2
	if bodyStart+size > len(response) {
		return response[bodyStart:]
	}
	return response[bodyStart : bodyStart+size]
}

// parseEmail parses a raw RFC822 email message and returns subject, from, to, date, body.
func parseEmail(raw string) (subject, from, to, date, body string) {
	headerEnd := strings.Index(raw, "\r\n\r\n")
	if headerEnd < 0 {
		headerEnd = strings.Index(raw, "\n\n")
		if headerEnd < 0 {
			return "", "", "", "", raw
		}
		headerEnd++
	}

	headers := raw[:headerEnd]
	if headerEnd+4 <= len(raw) {
		body = raw[headerEnd+4:]
	} else if headerEnd+2 <= len(raw) {
		body = raw[headerEnd+2:]
	} else {
		body = raw[headerEnd+1:]
	}

	for _, line := range strings.Split(headers, "\r\n") {
		if len(line) == 0 {
			continue
		}
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			continue
		}
		colonIdx := strings.Index(line, ":")
		if colonIdx < 0 {
			continue
		}
		name := strings.TrimSpace(line[:colonIdx])
		value := strings.TrimSpace(line[colonIdx+1:])
		switch strings.ToLower(name) {
		case "subject":
			subject = decodeMimeWord(value)
		case "from":
			from = decodeMimeWord(value)
		case "to":
			to = decodeMimeWord(value)
		case "date":
			date = value
		}
	}

	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.TrimRight(body, "\n")

	return subject, from, to, date, body
}

// decodeMimeWord decodes =?charset?encoding?encodedtext?= MIME encoded words.
func decodeMimeWord(s string) string {
	result := strings.Builder{}
	remaining := s
	for {
		idx := strings.Index(remaining, "=?")
		if idx < 0 {
			result.WriteString(remaining)
			break
		}
		result.WriteString(remaining[:idx])
		remaining = remaining[idx+2:]
		endIdx := strings.Index(remaining, "?=")
		if endIdx < 0 {
			result.WriteString("=?" + remaining)
			break
		}
		encodedWord := remaining[:endIdx]
		remaining = remaining[endIdx+2:]

		parts := strings.SplitN(encodedWord, "?", 3)
		if len(parts) < 3 {
			result.WriteString("=?" + encodedWord + "?=")
			continue
		}
		_ = parts[0] // charset
		encoding := strings.ToUpper(parts[1])
		text := parts[2]

		switch encoding {
		case "B":
			decoded, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				result.WriteString("=?" + encodedWord + "?=")
			} else {
				result.WriteString(string(decoded))
			}
		case "Q":
			result.WriteString(decodeQuotedPrintable(text))
		default:
			result.WriteString("=?" + encodedWord + "?=")
		}
	}
	return result.String()
}

// decodeQuotedPrintable decodes a quoted-printable encoded string.
func decodeQuotedPrintable(s string) string {
	result := strings.Builder{}
	for i := 0; i < len(s); i++ {
		if s[i] == '_' {
			result.WriteByte(' ')
		} else if s[i] == '=' && i+2 < len(s) {
			hex := s[i+1 : i+3]
			val := atoi(hex)
			if val > 0 {
				result.WriteByte(byte(val))
				i += 2
			} else {
				result.WriteByte('=')
			}
		} else {
			result.WriteByte(s[i])
		}
	}
	return result.String()
}

// parseIMAPMultipleFetch parses a combined IMAP FETCH response containing multiple messages.
func parseIMAPMultipleFetch(response string) []string {
	var messages []string

	lines := strings.Split(response, "\n")
	var currentMsg strings.Builder
	inBody := false
	bodyRemaining := 0

	for _, line := range lines {
		if strings.Contains(line, " FETCH (RFC822 {") {
			if currentMsg.Len() > 0 {
				messages = append(messages, currentMsg.String())
			}
			currentMsg.Reset()
			inBody = true
			idx := strings.Index(line, "{")
			if idx >= 0 {
				endIdx := strings.Index(line[idx:], "}")
				if endIdx >= 0 {
					bodyRemaining = atoi(line[idx+1 : idx+endIdx])
				}
			}
			bodyStart := strings.Index(line, "}\r\n")
			if bodyStart >= 0 {
				bodyContent := line[bodyStart+3:]
				currentMsg.WriteString(bodyContent)
				bodyRemaining -= len(bodyContent)
			}
		} else if inBody {
			currentMsg.WriteString(line)
			currentMsg.WriteString("\n")
			bodyRemaining -= len(line) + 1
			if bodyRemaining <= 0 {
				inBody = false
			}
		}
	}

	if currentMsg.Len() > 0 {
		messages = append(messages, currentMsg.String())
	}

	return messages
}

// extractMessageID extracts the Message-ID header from a raw email message.
func extractMessageID(raw string) string {
	for _, line := range strings.Split(raw, "\r\n") {
		if len(line) == 0 {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "message-id:") {
			id := strings.TrimSpace(line[len("Message-ID:"):])
			id = strings.Trim(id, "<>")
			return id
		}
	}
	return ""
}

// makePreview returns a short plain-text preview.
func makePreview(text string) string {
	t := strings.ReplaceAll(text, "\r", " ")
	t = strings.ReplaceAll(t, "\n", " ")
	t = strings.Join(strings.Fields(t), " ")
	runes := []rune(t)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return t
}

type imapFolder struct {
	Name string
	Type string
}

// parseIMAPList parses folder names from an IMAP LIST response.
func parseIMAPList(response string) []imapFolder {
	var out []imapFolder
	for _, line := range strings.Split(response, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToUpper(line), "* LIST") {
			continue
		}
		// find quoted name at end, or last atom
		name := ""
		// try quoted string after delimiter
		idx := strings.LastIndex(line, "\"")
		if idx > 0 {
			// find matching quote
			// walk backward? easier: find last "..." segment
			start := strings.LastIndex(line[:idx], "\"")
			if start >= 0 && start < idx {
				name = line[start+1 : idx]
			}
		}
		if name == "" {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				name = parts[len(parts)-1]
				name = strings.Trim(name, "\"")
			}
		}
		if name == "" || name == "." || name == "/" {
			continue
		}
		flags := strings.ToLower(line)
		ftype := folderType(name)
		// prefer special-use flags when present
		switch {
		case strings.Contains(flags, "\\sent"):
			ftype = "sent"
		case strings.Contains(flags, "\\drafts"):
			ftype = "drafts"
		case strings.Contains(flags, "\\trash") || strings.Contains(flags, "\\bin"):
			ftype = "trash"
		case strings.Contains(flags, "\\junk") || strings.Contains(flags, "\\spam"):
			ftype = "spam"
		case strings.Contains(flags, "\\archive"):
			ftype = "archive"
		case strings.Contains(flags, "\\inbox"):
			ftype = "inbox"
		}
		out = append(out, imapFolder{Name: name, Type: ftype})
	}
	return out
}

func imapQuote(name string) string {
	return "\"" + strings.ReplaceAll(strings.ReplaceAll(name, "\\", "\\\\"), "\"", "\\\"") + "\""
}

func folderStoreName(name, ftype string) string {
	switch ftype {
	case "inbox":
		return "Inbox"
	case "sent":
		return "Sent"
	case "drafts":
		return "Drafts"
	case "trash":
		return "Trash"
	case "spam":
		return "Spam"
	case "archive":
		return "Archive"
	default:
		return name
	}
}

// parseSearchNumbers extracts message numbers from an IMAP SEARCH answer.
func parseSearchNumbers(answer string) []int {
	parts := strings.Fields(answer)
	var nums []int
	started := false
	for _, p := range parts {
		if p == "SEARCH" {
			started = true
			continue
		}
		if !started {
			continue
		}
		if n := atoi(p); n > 0 {
			nums = append(nums, n)
		}
	}
	return nums
}

func atoi(s string) int {
	var n int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func mustAtoi(s string) int {
	n := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		}
	}
	return n
}

func mustAtoi64(s string) int64 {
	n := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		}
	}
	return int64(n)
}

// col decodes a JSON-encoded column value (string/number/bool/null) to a plain string.
func col(v json.RawMessage) string {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}
	// number/bool
	t := strings.TrimSpace(string(v))
	if t == "null" {
		return ""
	}
	return strings.Trim(t, "\"")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func main() {}