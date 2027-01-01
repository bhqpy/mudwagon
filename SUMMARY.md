# Zusammenfassung: Mudwagon E-Mail-App für Leafen

## App-Übersicht

| Eigenschaft | Wert |
|------------|------|
| **Name** | Mudwagon |
| **App-ID** | `de.bhqpy.mudwagon` |
| **Slug** | `mudwagon` |
| **Version** | 0.2.15 |
| **Entwickler** | bhqpy (https://github/bhqpy) |
| **Mindestens Leafen** | 1.0.0 |
| **Beschreibung** | E-Mail-App mit Unterstützung für IMAP/SMTP und JMAP, jeder Benutzer kann bis zu 10 eigene Mail-Konten einrichten |

## Architektur

- `leafen-service-app.json` – Manifest
- `ui/` – Bildschirm (SPA, inline JS)
- `worker/` – Go-Worker (WASM)
- `data/` – SQL-Migrationen
- `tables/` – Leafen-Datenbank-Definition (Aufgaben/Anfragen)

## Kernfunktionen

- Mehrere Konten pro Benutzer (IMAP/SMTP oder JMAP)
- 3-Spalten-UI: Ordner · Liste · Nachricht
- Sandbox-Anzeige für Mail-Inhalte
- Sync pro Konto, Ordnerzuordnung
- Aufgabenliste + Freigabeablauf für neue Verbindungen
- Leafen-Benachrichtigungen bei Fehlern

## Status

Erste nutzbare Version. Auto-Erkennung (MX/Autodiscover) und vollständiger IMAP-Ordnerabgleich sind noch ausbaubar.
