# Backup und Updates

## Was du sichern solltest

| Was | Warum |
|---|---|
| **Der ganze Datenordner** (`./data`, im Container `/data`) | Er enthält Datenbank, `secret.key`, Cover, Avatare, Wörterbücher, Originale und Papierkorb. |
| **`secret.key`** (im Datenordner) | Sie verschlüsselt gespeicherte Geheimnisse: Zugangsdaten von Anbietern und Download-Clients, Passkey- und TOTP-Geheimnisse. Eine Datenbank ohne ihre `secret.key` lässt sich nicht vollständig wiederherstellen: Du müsstest Schlüssel und Passwörter neu eintragen, und Passkeys und Authenticator-Apps funktionieren nicht mehr. Halte den Schlüssel in jedem Backup zusammen mit der Datenbank. |
| **Deine Bibliotheksordner** | Die Dateien selbst. Sichere sie wie jede andere Mediensammlung. Metadaten liegen auch neben den Dateien ([NFO-Dateien](../../nfo.md), und in den Dateien verwalteter Bibliotheken mit Zurückschreiben). |

`cache/` im Datenordner kannst du weglassen: Er enthält wiederherstellbare Caches (Kobo-Dateien, Comic-Seiten und vorgelesenes Audio). `narrations/` enthält das Audio [vertonter Bücher](read-aloud.md#ganze-bücher-vertonen): Es kann groß werden und lässt sich neu erzeugen, das dauert aber Stunden. `originals/` und `trash/` sind Kopien von Dateien, die du vielleicht behalten willst, siehe [Originale behalten](conversion.md#originale-behalten).

## Ein konsistentes Backup machen

Die Datenbank läuft im WAL-Modus von SQLite: Neueste Änderungen stehen in `tsundoku.db-wal` neben `tsundoku.db`. Kopierst du nur `tsundoku.db`, während der Server läuft, können sie fehlen oder ein inkonsistenter Stand entsteht. Nimm eine dieser Möglichkeiten:

**Container stoppen, dann den Ordner kopieren.** Einfach und sicher:

```sh
docker compose stop tsundoku
tar czf tsundoku-data-$(date +%F).tar.gz data/
docker compose start tsundoku
```

**Oder einen Snapshot des Dateisystems** (LVM, ZFS, Btrfs), der den ganzen Datenordner umfasst.

**Oder die laufende Datenbank mit dem eigenen Werkzeug von SQLite sichern**, wenn `sqlite3` auf dem Host installiert ist (im Image ist es nicht):

```sh
sqlite3 data/tsundoku.db ".backup 'backup/tsundoku.db'"
cp data/secret.key backup/
```

und die übrigen Ordner (`covers/`, `avatars/`, ...) wie gewohnt kopieren. Das ist übliche SQLite-Praxis, keine Funktion von Tsundoku.

Teste eine Wiederherstellung einmal: Starte einen zweiten Container mit dem wiederhergestellten Ordner auf einem anderen Port und melde dich an.

## Wiederherstellen

1. Stoppe den Container und spiele den Ordner zurück (Datenbankdateien und `secret.key` aus demselben Backup).
2. Starte ihn wieder. Stellst du eine einfache `.backup`-Kopie wieder her, lösche vorher eine übrig gebliebene `tsundoku.db-wal` und `tsundoku.db-shm`.
3. Starte einen Scan, falls sich deine Bibliotheksdateien seit dem Backup geändert haben.

## Den Container aktualisieren

```sh
docker compose pull
docker compose up -d
```

Datenbankmigrationen laufen beim Start automatisch. Lies vor dem Update die [Versionshinweise](release-notes.md); die vollständige Liste steht in der [CHANGELOG.md](../../../CHANGELOG.md). Tags: `latest` folgt dem neuesten Release, `x.y.z` pinnt eines, `edge` ist der Entwicklungszweig ([Installation](installation.md#image-tags)). Möchtest du Updates selbst bestimmen, pinne in der Compose-Datei einen Versions-Tag.

Mach vor dem Update ein Backup. Die neue Version liest deinen Datenordner und migriert ihn beim Start sofort vorwärts.

## Zurückrollen

Migrationen gehen nur vorwärts: Es gibt keine Down-Migrationen, daher ist nicht gesichert, dass eine ältere Version eine Datenbank lesen kann, die eine neuere schon migriert hat. So rollst du zurück:

1. Stoppe den Container.
2. Spiele den Datenordner aus dem Backup vor dem Update zurück.
3. Trage in der Compose-Datei den älteren Versions-Tag ein (zum Beispiel `ghcr.io/tsundoku-shelf/tsundoku:0.1.0`) und führe `docker compose up -d` aus.

Ohne Backup ist ein Rollback ein Glücksspiel; das ist der Grund, eines zu machen.

## Prüfen, ob es läuft

Das Image hat einen Health-Check, `docker ps` zeigt also `healthy`. Du kannst ihn auch von Hand ausführen:

```sh
docker exec tsundoku tsundoku healthcheck && echo ok
docker exec tsundoku tsundoku version
```
