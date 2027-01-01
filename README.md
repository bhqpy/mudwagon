# Mudwagon

Mudwagon ist eine E-Mail-App für [Leafen](https://github.com/leafen-org/leafen) (App-Plattform).  
Sie unterstützt IMAP/SMTP und JMAP, mehrere Konten pro Benutzer, eine 3-Spalten-Ansicht und einen einfachen Freigabe-Ablauf für neue Verbindungen.

## Funktionen

- **Mehrere Mail-Konten pro Benutzer** (bis zu 10)
- **IMAP/SMTP** und **JMAP**
- **3-Spalten-UI**: Ordner · Mail-Liste · Mail-Inhalt
- **Sichere Mail-Anzeige** (Sandbox, kein Skript aus Mails)
- **Anhänge** (Download; JMAP-Anhänge werden gespeichert)
- **Aufgaben & Freigabe**: neue/geänderte Verbindungen werden als Aufgabe angelegt; Admins können freigeben
- **Benachrichtigungen** bei Sync-Fehlern (Leafen-Notices)
- UI auf Deutsch, Englisch und Koreanisch

## Projektstruktur

```
leafen-service-app.json   Manifest
ui/                       Bildschirm (SPA, inline JS)
  index.html
  icon.svg
  leafen.js
  leafen-doc.js
  locales/                de/en/ko
worker/                   Go-Worker (WASM)
  main.go
  host*.go
  go.mod
data/                     SQL-Migrationen
tables/                   Leafen-Datenbank-Definition (Aufgaben/Anfragen)
SUMMARY.md                Ausführliche Projektzusammenfassung
```

## Build

```bash
# Worker bauen
cd worker
GOWORK=off GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o ../workers/main.wasm -trimpath -buildvcs=false -ldflags='-s -w' .

# App paketieren
cd ..
leafen app build .
```

## Installation

In Leafen: **Server admin → Apps → Install from file** und die erzeugte `mudwagon-<version>.zip` auswählen.

## Hinweise

- Zugangsdaten werden sicher von Leafen verwaltet (die App sieht sie nicht).
- Neue Verbindungen starten als „wartet auf Freigabe“ und müssen von einem Admin freigegeben werden.
- Auto-Erkennung (MX/Autodiscover) ist noch nicht eingebaut.

## Lizenz

Apache-2.0 (siehe Leafen SDK-Hinweise im Code).
